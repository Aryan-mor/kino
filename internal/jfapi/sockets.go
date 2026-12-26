package jfapi

import (
	"slices"
	"sync"
	"time"
)

// maxQueued is how many messages may wait for a slow app before its connection is ended.
const maxQueued = 128

// socket is one open connection of an app.
type socket struct {
	out chan socketMessage
	end func()
}

// sockets knows the open connections of every signed-in device, by its token.
type sockets struct {
	mu   sync.Mutex
	open map[string][]*socket
	// gone is called with the token of a device that had no connection for the time grace.
	gone  func(token string)
	grace time.Duration
}

func (s *sockets) add(token string, c *socket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open[token] = append(s.open[token], c)
}

func (s *sockets) remove(token string, c *socket) {
	s.mu.Lock()
	left := slices.DeleteFunc(s.open[token], func(o *socket) bool { return o == c })
	if s.open[token] = left; len(left) == 0 {
		delete(s.open, token)
	}
	s.mu.Unlock()
	s.watch(token)
}

func (s *sockets) connected(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open[token]) > 0
}

// watch calls gone after a while when a device has no connection now and none then.
func (s *sockets) watch(token string) {
	if s.connected(token) {
		return
	}
	time.AfterFunc(s.grace, func() {
		if !s.connected(token) {
			s.gone(token)
		}
	})
}

// send queues a message for every connection of a device. It never waits: an app that does not read
// its messages is cut off, and gets everything again when it connects and joins anew.
func (s *sockets) send(token string, m socketMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.open[token] {
		select {
		case c.out <- m:
		default:
			c.end()
		}
	}
}
