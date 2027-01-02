package main

import (
	"os"
	"sync"
	"time"
)

// transmitTime is longer than the longest telegram takes at the lowest baud
// rate: 31 bytes with 12 bits each at 9600 baud are 39 ms.
const transmitTime = 100 * time.Millisecond

// connection is a serial port that it is safe to close at any time. Close waits
// until the last telegram has left the adapter, because the controller could
// combine a part of a write with the next telegram. The kernel does not know for
// all USB adapters when they have sent everything.
type connection struct {
	file  *os.File
	mutex sync.Mutex
	sent  time.Time
}

func (c *connection) Read(data []byte) (int, error) {
	return c.file.Read(data)
}

func (c *connection) Write(data []byte) (int, error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	n, err := c.file.Write(data)
	c.sent = time.Now()
	return n, err
}

func (c *connection) SetDeadline(t time.Time) error {
	return c.file.SetDeadline(t)
}

func (c *connection) Close() error {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	time.Sleep(time.Until(c.sent.Add(transmitTime)))
	return c.file.Close()
}
