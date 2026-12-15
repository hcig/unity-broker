package main

import (
	"net"
	"sync"

	"google.golang.org/protobuf/proto"
)

const (
	PubSubTopicBasic = "basic"
)

// RemoteClient describes a client by its address and a channel for its mesages
type RemoteClient struct {
	Client net.Conn
	Chan   chan proto.Message
}

// Pubsub describes a publish/subscribe broker with different topics to subscribe on.
type Pubsub struct {
	nm          *NetworkMgr
	mu          sync.Mutex
	subs        map[string]*sync.Map
	closed      bool
	HasMessages chan bool
	done        chan struct{}
}

// NewPubsub creates a new Pubsub.
func NewPubsub(nm *NetworkMgr) *Pubsub {
	ps := &Pubsub{}
	ps.nm = nm
	ps.subs = make(map[string]*sync.Map)
	ps.subs[PubSubTopicBasic] = &sync.Map{}
	ps.HasMessages = make(chan bool, 16)
	ps.done = make(chan struct{})
	return ps
}

// Done is closed when the Pubsub is closed.
func (ps *Pubsub) Done() <-chan struct{} {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.done
}

// IsClosed reports whether the Pubsub has been closed.
func (ps *Pubsub) IsClosed() bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.closed
}

// Subscribe a client to a topic.
func (ps *Pubsub) Subscribe(topic string, client net.Conn) {
	if client == nil {
		return
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.closed {
		return
	}
	if ps.subs[topic] == nil {
		ps.subs[topic] = &sync.Map{}
	}
	s := client.RemoteAddr().String()
	if _, ok := ps.subs[topic].Load(s); !ok {
		ps.subs[topic].Store(s, &RemoteClient{
			Client: client,
			Chan:   make(chan proto.Message, 8),
		})
	}
}

// Unsubscribe a client from a topic.
func (ps *Pubsub) Unsubscribe(topic string, client string) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.subs[topic] == nil {
		return
	}
	_, _ = ps.subs[topic].LoadAndDelete(client)
}

// Publish a message to a topic.
func (ps *Pubsub) Publish(topic string, msg proto.Message) {
	ps.PublishWithOptions(topic, msg)
}

// PublishWithOptions publishes s message to a topic with a config if encryption should be used.
// Delivery is best-effort: clients whose queue is full are skipped so a slow
// client cannot block the broker.
func (ps *Pubsub) PublishWithOptions(topic string, msg proto.Message) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.closed {
		return
	}
	subs := ps.subs[topic]
	if subs == nil {
		return
	}
	subs.Range(func(k interface{}, client interface{}) bool {
		rc, ok := client.(*RemoteClient)
		if !ok || rc == nil || rc.Chan == nil {
			return true
		}
		select {
		case rc.Chan <- msg:
			ps.signal()
		default:
		}
		return true
	})
}

// signal notifies the publisher loop without blocking.
func (ps *Pubsub) signal() {
	select {
	case ps.HasMessages <- true:
	default:
	}
}

// Unicast sends a message to a client
func (ps *Pubsub) Unicast(client string, msg proto.Message) {
	ps.UnicastWithOptions(client, msg)
}

// UnicastWithOptions sends a message to a client with a config if encryption should be used.
func (ps *Pubsub) UnicastWithOptions(clientName string, msg proto.Message) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.closed {
		return
	}
	subs := ps.subs[PubSubTopicBasic]
	if subs == nil {
		return
	}
	value, ok := subs.Load(clientName)
	if !ok {
		return
	}
	client, ok := value.(*RemoteClient)
	if !ok || client == nil || client.Chan == nil {
		return
	}
	select {
	case client.Chan <- msg:
		ps.signal()
	default:
	}
}

// Clients returns a snapshot of all subscribed clients. The caller may use the
// returned values without holding the Pubsub lock.
func (ps *Pubsub) Clients() []*RemoteClient {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	var clients []*RemoteClient
	for _, subs := range ps.subs {
		if subs == nil {
			continue
		}
		subs.Range(func(k interface{}, c interface{}) bool {
			if rc, ok := c.(*RemoteClient); ok && rc != nil {
				clients = append(clients, rc)
			}
			return true
		})
	}
	return clients
}

func (ps *Pubsub) GetClients() []string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	var clients []string
	subs := ps.subs[PubSubTopicBasic]
	if subs == nil {
		return clients
	}
	subs.Range(func(k interface{}, c interface{}) bool {
		if s, ok := k.(string); ok {
			clients = append(clients, s)
		}
		return true
	})
	return clients
}

// Close unsubscribes all clients from all topics.
func (ps *Pubsub) Close() {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.closed {
		return
	}
	ps.closed = true
	if ps.done != nil {
		close(ps.done)
	}
	for _, clients := range ps.subs {
		if clients == nil {
			continue
		}
		clients.Range(func(k interface{}, c interface{}) bool {
			if rc, ok := c.(*RemoteClient); ok && rc != nil && rc.Chan != nil {
				close(rc.Chan)
			}
			return true
		})
	}
}
