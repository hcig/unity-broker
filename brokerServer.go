package main

import (
	"context"
	"errors"
	"fmt"
	"net"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"viveSyncBroker/pb"
)

// BrokerServer is the central gRPC broker server
type BrokerServer struct {
	nm       *NetworkMgr
	handlers map[messages.CommandType]func(com *messages.Command) error
}

func NewBrokerServer(nm *NetworkMgr) *BrokerServer {
	return &BrokerServer{
		nm:       nm,
		handlers: make(map[messages.CommandType]func(com *messages.Command) error),
	}
}

// Serve accepts clients from the network manager's listener.
func (s *BrokerServer) Serve() {
	if s.nm == nil || s.nm.conn == nil {
		return
	}
	s.serve(s.nm.conn)
}

// serve accepts clients from ln until the listener is closed.
func (s *BrokerServer) serve(ln net.Listener) {
	defer s.nm.Close()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				fmt.Printf("Error receiving: %v\n", err)
			}
			return
		}
		if conn != nil {
			go s.nm.HandleClient(conn)
		}
	}
}

func (s *BrokerServer) ReceiveCommand(cmd *messages.Command) (*messages.Ack, error) {
	if cmd == nil {
		return nil, fmt.Errorf("cannot receive nil command")
	}
	hdl, found := s.handlers[cmd.Command]
	if !found {
		return nil, fmt.Errorf("no handler registered for command %s", cmd.Command)
	}
	go func() {
		if err := hdl(cmd); err != nil {
			fmt.Printf("Error on handler for %s: %v\n", cmd.Command, err)
		}
	}()
	return &messages.Ack{
		Source:  cmd.Source,
		Command: cmd.Command,
	}, nil
}

func (s *BrokerServer) RequestCommand(context.Context, *messages.Command) (*messages.Command, error) {
	return nil, status.Errorf(codes.Unimplemented, "method RequestCommand not implemented")
}

func (s *BrokerServer) Register(t messages.CommandType, cmd func(com *messages.Command) error) {
	if cmd == nil {
		return
	}
	if s.handlers == nil {
		s.handlers = make(map[messages.CommandType]func(com *messages.Command) error)
	}
	s.handlers[t] = cmd
}
