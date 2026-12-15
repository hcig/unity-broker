package main

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"google.golang.org/protobuf/encoding/protodelim"
	"google.golang.org/protobuf/proto"
	messages "viveSyncBroker/pb"
)

func FuzzParseCommand(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("not-a-command"))
	seed, _ := proto.Marshal(&messages.Command{
		Command: messages.CommandType_EchoCommand,
		Payload: &messages.Payload{},
	})
	f.Add(seed)

	f.Fuzz(func(t *testing.T, data []byte) {
		cmd, err := ParseCommand(data, "fuzz-source")
		if err != nil {
			return
		}
		if cmd == nil || cmd.Source != "fuzz-source" {
			t.Fatalf("ParseCommand returned %#v", cmd)
		}
		if _, err := proto.Marshal(cmd); err != nil {
			t.Fatalf("parsed command cannot be marshalled: %v", err)
		}
	})
}

func FuzzUpdateTimestamp(f *testing.F) {
	f.Add([]byte{})
	seed, _ := proto.Marshal(&messages.Command{})
	f.Add(seed)

	f.Fuzz(func(t *testing.T, data []byte) {
		cmd := &messages.Command{}
		if err := proto.Unmarshal(data, cmd); err != nil {
			cmd = &messages.Command{}
		}
		UpdateTimestamp(cmd)
		if cmd.Timestamp == nil {
			t.Fatal("timestamp was not set")
		}
		if cmd.Payload == nil {
			t.Fatal("payload was not created")
		}
	})
}

func FuzzReadDelimited(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0x00})
	// Length prefix of 2^31-1 with no payload: must be rejected before allocating.
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0x07})
	var buf bytes.Buffer
	_, _ = protodelim.MarshalTo(&buf, &messages.Command{Command: messages.CommandType_GetCommand})
	f.Add(buf.Bytes())

	f.Fuzz(func(t *testing.T, data []byte) {
		cmd := &messages.Command{}
		if err := readDelimited(bufio.NewReader(bytes.NewReader(data)), cmd); err != nil {
			return
		}
		if _, err := proto.Marshal(cmd); err != nil {
			t.Fatalf("decoded command cannot be marshalled: %v", err)
		}
	})
}

func FuzzGzHandler(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("hello gzip"))

	f.Fuzz(func(t *testing.T, data []byte) {
		var gh GzHandler
		gh.Setup()
		packed, err := gh.Pack(data)
		if err != nil {
			return
		}
		unpacked, err := gh.Unpack(packed)
		if err != nil {
			t.Fatalf("Unpack(Pack(%d bytes)): %v", len(data), err)
		}
		if !bytes.Equal(unpacked, data) {
			t.Fatalf("round trip mismatch: got %d bytes, want %d", len(unpacked), len(data))
		}
	})
}

func FuzzGzHandlerUnpack(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("not gzip"))
	f.Add([]byte{0x1f, 0x8b, 0x08, 0x00})

	f.Fuzz(func(t *testing.T, data []byte) {
		var gh GzHandler
		_, _ = gh.Unpack(data)
	})
}

func FuzzCommandHandler(f *testing.F) {
	f.Add("EchoCommand", []byte{})
	f.Add("NotACommand", []byte{})
	f.Add("", []byte{0x08, 0x02})

	f.Fuzz(func(t *testing.T, name string, data []byte) {
		ch := NewCommandHandler(&NetworkMgr{})
		ch.Register(name, func(*messages.Command, *CommandHandler) error { return nil })
		if _, known := messages.CommandType_value[name]; !known && len(ch.handlers) != 0 {
			t.Fatalf("unknown command %q registered %d handlers", name, len(ch.handlers))
		}
		cmd := &messages.Command{}
		_ = proto.Unmarshal(data, cmd)
		_ = ch.Handle(cmd)
	})
}

func FuzzPubsub(f *testing.F) {
	f.Add("basic", "client", []byte("payload"))
	f.Add("missing", "nobody", []byte{})

	f.Fuzz(func(t *testing.T, topic, clientName string, payload []byte) {
		ps := NewPubsub(nil)
		conn := newMemoryConn("fuzz-client", nil)
		ps.Subscribe(topic, conn)
		msg := &messages.Command{Source: string(payload)}
		ps.Publish(topic, msg)
		ps.Unicast(clientName, msg)
		ps.Unicast(PubSubTopicBasic, msg)
		ps.Close()
		ps.Close()
	})
}

func FuzzListenClient(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0x00})
	var buf bytes.Buffer
	_, _ = protodelim.MarshalTo(&buf, &messages.Command{Command: messages.CommandType_EchoCommand})
	f.Add(buf.Bytes())

	f.Fuzz(func(t *testing.T, data []byte) {
		nm := &NetworkMgr{
			Pubsub:       NewPubsub(nil),
			Persist:      &fakeHandler{},
			BrokerServer: NewBrokerServer(nil),
			clients:      make(map[string]net.Conn),
		}
		nm.BrokerServer.Register(messages.CommandType_EchoCommand, func(*messages.Command) error { return nil })
		conn := newMemoryConn("fuzz-client", data)
		nm.ListenClient(conn)
	})
}

func FuzzRESTHandlers(f *testing.F) {
	f.Add(uint8(0), uint8(0), []byte(`{"participant":3}`))
	f.Add(uint8(1), uint8(1), []byte(`{"trial":2}`))
	f.Add(uint8(2), uint8(1), []byte(`{"g":true}`))
	f.Add(uint8(3), uint8(0), []byte(`{"note":"x"}`))
	f.Add(uint8(4), uint8(0), []byte{})
	f.Add(uint8(5), uint8(0), []byte{})

	f.Fuzz(func(t *testing.T, route, methodSel uint8, body []byte) {
		fake := &fakeHandler{lastParticipant: 3, lastTrial: 4}
		nm := &NetworkMgr{Pubsub: NewPubsub(nil), Persist: fake}
		restore := withNetMgr(nm)
		defer restore()
		prevTS := tsConfigForTest()
		defer prevTS()

		methods := []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete}
		method := methods[int(methodSel)%len(methods)]
		req := httptest.NewRequest(method, "/", bytes.NewReader(body))
		rec := httptest.NewRecorder()

		switch int(route) % 6 {
		case 0:
			ParticipantsHandler(rec, req)
		case 1:
			TrialsHandler(rec, req)
		case 2:
			nm.GesturesOverrideHandler(rec, req)
		case 3:
			QuestionnairesHandler(rec, req)
		case 4:
			RConnectionHandler(rec, req)
		case 5:
			req = mux.SetURLVars(req, map[string]string{"part": "1", "trial": "2"})
			RTimeseriesQueryHandler(rec, req)
		}
	})
}
