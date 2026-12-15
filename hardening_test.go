package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	messages "viveSyncBroker/pb"
)

func TestUpdateTimestampCreatesMissingPayload(t *testing.T) {
	cmd := &messages.Command{}
	UpdateTimestamp(cmd)
	if cmd.Payload == nil {
		t.Fatal("UpdateTimestamp did not create a payload")
	}
	if cmd.Timestamp == nil {
		t.Fatal("UpdateTimestamp did not set a timestamp")
	}
	// A nil command must be ignored rather than panic.
	UpdateTimestamp(nil)
}

func TestReadDelimitedRejectsOversizedMessage(t *testing.T) {
	var buf bytes.Buffer
	var prefix [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(prefix[:], MaxMessageSize+1)
	buf.Write(prefix[:n])

	err := readDelimited(bufio.NewReader(&buf), &messages.Command{})
	if !errors.Is(err, ErrMessageTooLarge) {
		t.Fatalf("readDelimited error = %v, want ErrMessageTooLarge", err)
	}
}

func TestPubsubUnicastUnknownClientIsNoop(t *testing.T) {
	ps := NewPubsub(nil)
	defer ps.Close()
	ps.Unicast("does-not-exist", &messages.Command{})
}

func TestPubsubPublishDoesNotBlockOnFullClient(t *testing.T) {
	ps := NewPubsub(nil)
	conn := newMemoryConn("slow-client", nil)
	ps.Subscribe(PubSubTopicBasic, conn)

	value, _ := ps.subs[PubSubTopicBasic].Load(conn.RemoteAddr().String())
	client := value.(*RemoteClient)
	for i := 0; i < cap(client.Chan); i++ {
		client.Chan <- &messages.Command{}
	}

	done := make(chan struct{})
	go func() {
		ps.Publish(PubSubTopicBasic, &messages.Command{})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on a full client queue")
	}
	ps.Close()
}

func TestCommandHandlerRegisterUnknownNameIgnored(t *testing.T) {
	ch := NewCommandHandler(&NetworkMgr{})
	ch.Register("NotARealCommand", func(*messages.Command, *CommandHandler) error { return nil })
	if len(ch.handlers) != 0 {
		t.Fatalf("unknown command registered %d handlers", len(ch.handlers))
	}
	ch.Register("EchoCommand", nil)
	if len(ch.handlers) != 0 {
		t.Fatal("nil handler was registered")
	}
}

func TestNetworkMgrCloseIsIdempotent(t *testing.T) {
	nm := &NetworkMgr{
		Pubsub:            NewPubsub(nil),
		ShutdownCompleted: make(chan bool, 1),
	}
	nm.Close()
	nm.Close()
	select {
	case <-nm.ShutdownCompleted:
	default:
		t.Fatal("Close did not signal shutdown")
	}
}

func TestBrokerServerServeStopsOnListenerError(t *testing.T) {
	nm := &NetworkMgr{
		Pubsub:            NewPubsub(nil),
		conn:              &closingListener{},
		ShutdownCompleted: make(chan bool, 1),
	}
	srv := NewBrokerServer(nm)
	done := make(chan struct{})
	go func() {
		srv.Serve()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Serve did not stop after an accept error")
	}
}

func TestRConnectionHandlerWithoutConfiguration(t *testing.T) {
	restore := tsConfigForTest()
	defer restore()

	rec := httptest.NewRecorder()
	RConnectionHandler(rec, httptest.NewRequest(http.MethodGet, "/r/connection", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestRTimeseriesHandlerWithWrongPersistence(t *testing.T) {
	nm := &NetworkMgr{Persist: &fakeHandler{}}
	restore := withNetMgr(nm)
	defer restore()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/r/timeseries/1/2", nil)
	req = mux.SetURLVars(req, map[string]string{"part": "1", "trial": "2"})
	RTimeseriesQueryHandler(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestSendClientIgnoresNilInputs(t *testing.T) {
	nm := &NetworkMgr{}
	nm.SendClient(nil, nil)
	nm.SendClient(newMemoryConn("client", nil), nil)
}
