package main

import (
	"bufio"
	"crypto/tls"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
	messages "viveSyncBroker/pb"
	"viveSyncBroker/persistence"

	"github.com/gorilla/mux"
	"google.golang.org/protobuf/encoding/protodelim"
	"google.golang.org/protobuf/proto"
)

var (
	PlainMode = true
)

// writeTimeout bounds a single write to a client so a stalled client cannot
// block the broker forever.
const writeTimeout = 10 * time.Second

type NetworkMgr struct {
	conn              net.Listener
	Pubsub            *Pubsub
	BrokerServer      *BrokerServer
	Persist           persistence.Handler
	ShutdownCompleted chan bool

	clientsMu sync.Mutex
	clients   map[string]net.Conn
	sendMu    sync.Mutex
	closeOnce sync.Once
}

func NewNetworkMgr() *NetworkMgr {
	pm, err := strconv.ParseBool(os.Getenv("PLAIN_MODE"))
	if err != nil {
		pm = false
	}
	PlainMode = pm
	nm := &NetworkMgr{}
	nm.Pubsub = NewPubsub(nm)
	nm.Persist = persistence.Factory()
	nm.ShutdownCompleted = make(chan bool, 1)
	nm.clients = make(map[string]net.Conn)
	return nm
}

func (nm *NetworkMgr) Connect() error {
	var (
		ln  net.Listener
		err error
	)
	// gRPC Connection
	if os.Getenv("BROKER_SSL") == "true" {
		cer, cerr := tls.LoadX509KeyPair("certs/server.crt", "certs/server.key")
		if cerr != nil {
			return cerr
		}
		ln, err = tls.Listen(
			"tcp4",
			"0.0.0.0:"+os.Getenv("BROKER_PORT"),
			&tls.Config{
				Certificates: []tls.Certificate{cer},
			},
		)
	} else {
		ln, err = net.Listen(
			"tcp4",
			"0.0.0.0:"+os.Getenv("BROKER_PORT"),
		)
	}
	if err != nil {
		return err
	}
	nm.conn = ln
	nm.BrokerServer = NewBrokerServer(nm)
	RegisterCommands(nm)
	go nm.BrokerServer.serve(ln)
	go nm.Publish()
	log.Println("Protobuf/TCP: Listening on Port " + os.Getenv("BROKER_PORT"))

	router := mux.NewRouter()
	router.StrictSlash(true)
	router.HandleFunc("/", HomeHandler)
	router.HandleFunc("/participants", ParticipantsHandler)
	router.HandleFunc("/trials", TrialsHandler)
	router.HandleFunc("/questionnaires", QuestionnairesHandler)
	router.HandleFunc("/override-gestures", nm.GesturesOverrideHandler)

	// R connection
	r := router.PathPrefix("/r").Subrouter()
	r.HandleFunc("/connection", RConnectionHandler)
	r.HandleFunc("/timeseries/{part}/{trial}", RTimeseriesQueryHandler)

	log.Println("REST: Listening on Port " + os.Getenv("REST_PORT"))
	server := &http.Server{
		Addr:              "0.0.0.0:" + os.Getenv("REST_PORT"),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return server.ListenAndServe()
}

func (nm *NetworkMgr) addClient(conn net.Conn) {
	nm.clientsMu.Lock()
	defer nm.clientsMu.Unlock()
	if nm.clients == nil {
		nm.clients = make(map[string]net.Conn)
	}
	nm.clients[conn.RemoteAddr().String()] = conn
}

func (nm *NetworkMgr) removeClient(addr string) {
	nm.clientsMu.Lock()
	defer nm.clientsMu.Unlock()
	delete(nm.clients, addr)
}

// ClientCount returns the number of currently connected clients.
func (nm *NetworkMgr) ClientCount() int {
	nm.clientsMu.Lock()
	defer nm.clientsMu.Unlock()
	return len(nm.clients)
}

// HasClient reports whether a client with the given remote address is
// currently connected.
func (nm *NetworkMgr) HasClient(addr string) bool {
	nm.clientsMu.Lock()
	defer nm.clientsMu.Unlock()
	_, ok := nm.clients[addr]
	return ok
}

func (nm *NetworkMgr) HandleClient(conn net.Conn) {
	if conn == nil {
		return
	}
	nm.addClient(conn)
	go nm.ListenClient(conn)
}

func (nm *NetworkMgr) ListenClient(conn net.Conn) {
	reader := bufio.NewReader(conn)
	// If new client is joining, add and subscribe
	nm.Pubsub.Subscribe(PubSubTopicBasic, conn)
	cSrc := conn.RemoteAddr().String()
	defer func() {
		nm.Pubsub.Unsubscribe(PubSubTopicBasic, cSrc)
		nm.removeClient(cSrc)
	}()
	for !nm.Pubsub.IsClosed() {
		cmd := &messages.Command{}
		err := readDelimited(reader, cmd)
		if err == io.EOF {
			log.Println("Client closed connection", err)
			return
		}
		if err != nil {
			log.Println("Failed to read command:", err)
			return
		}
		cmd.Source = cSrc
		ack, err := nm.BrokerServer.ReceiveCommand(cmd)
		if err != nil {
			log.Println("Failed to execute command:", err)
			continue
		}
		if ack != nil {
			nm.SendClient(conn, ack)
		}
	}
}

func (nm *NetworkMgr) SendClient(conn net.Conn, message proto.Message) {
	if conn == nil || message == nil {
		return
	}
	nm.sendMu.Lock()
	defer nm.sendMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, err := protodelim.MarshalTo(conn, message)
	if err != nil {
		log.Println("Failed to marshal message:", err)
	}
}

// Broadcast publishes a Command to the PubSubTopicBasic topic.
func (nm *NetworkMgr) Broadcast(com *messages.Command) {
	nm.Pubsub.Publish(PubSubTopicBasic, com)
}

func (nm *NetworkMgr) Publish() {
	for {
		if nm.Pubsub.IsClosed() {
			return
		}
		select {
		case <-nm.Pubsub.Done():
			return
		case <-nm.Pubsub.HasMessages:
			for _, client := range nm.Pubsub.Clients() {
				nm.dispatchClient(client)
			}
		}
	}
}

// dispatchClient writes all queued messages for a client, stopping when the
// queue is empty or the client channel is closed.
func (nm *NetworkMgr) dispatchClient(client *RemoteClient) {
	for {
		select {
		case msg, ok := <-client.Chan:
			if !ok {
				return
			}
			if msg == nil {
				continue
			}
			nm.SendClient(client.Client, msg)
		default:
			return
		}
	}
}

func (nm *NetworkMgr) Close() {
	nm.closeOnce.Do(func() {
		if nm.Pubsub != nil {
			nm.Pubsub.Close()
		}
		if nm.conn != nil {
			_ = nm.conn.Close()
		}
		nm.clientsMu.Lock()
		clients := make([]net.Conn, 0, len(nm.clients))
		for _, conn := range nm.clients {
			clients = append(clients, conn)
		}
		nm.clients = make(map[string]net.Conn)
		nm.clientsMu.Unlock()
		for _, conn := range clients {
			_ = conn.Close()
		}
		if nm.ShutdownCompleted != nil {
			select {
			case nm.ShutdownCompleted <- true:
			default:
			}
		}
	})
}
