package server

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

// Client is an app's connection to a server.
type Client struct {
	c        net.Conn
	mu       sync.Mutex
	nextID   int64
	waiting  map[int64]chan *Reply
	err      error
	Build    string // the server's program
	code     string // what it is made of
	Vaults   bool   // it has AWS Vault for its sessions
	Icons    bool   // it chooses and keeps their icons
	Lists    bool   // it keeps the to-do lists
	Moves    bool   // sessions can be moved from and to it
	Projects bool   // it keeps the projects
	Groups   bool   // with the groups of their tabs
	Notices  bool   // it says what the user should know
	Updates  bool   // it updates Claude Code
}

// ErrLost: what was asked for may have been done or not.
var ErrLost = errors.New("The connection to the server was lost")

// Connect greets the server. onNews gets the updates of the watched sessions, and the overview if
// it follows that, in order, from a goroutine; onLost is called once, when the connection is gone.
func Connect(c net.Conn, onNews func(*Update, *Overview), onLost func()) (*Client, error) {
	k, _, err := connect(c, Call{}, onNews, onLost)
	return k, err
}

// connect also says who this device is, to a server on another computer, or where to be passed on to.
func connect(c net.Conn, hello Call, onNews func(*Update, *Overview), onLost func()) (*Client, *Reply, error) {
	k := &Client{c: c, waiting: map[int64]chan *Reply{}}
	go func() {
		in := bufio.NewReaderSize(c, 64<<10)
		for {
			line, err := in.ReadBytes('\n')
			if err != nil {
				break
			}
			var r Reply
			if json.Unmarshal(line, &r) != nil {
				break
			}
			if r.Update != nil {
				var u Update
				if json.Unmarshal(r.Update, &u) != nil {
					break
				}
				onNews(&u, nil)
				continue
			}
			if r.Overview != nil {
				onNews(nil, r.Overview)
				continue
			}
			if r.Page != nil {
				onNews(&Update{Page: r.Page}, nil)
				continue
			}
			if r.List != nil {
				onNews(&Update{List: r.List}, nil)
				continue
			}
			if r.Spaces != nil && r.ID == 0 {
				onNews(&Update{Spaces: r.Spaces}, nil)
				continue
			}
			if r.Notices != nil {
				onNews(&Update{Notices: r.Notices}, nil)
				continue
			}
			if r.Claude != nil {
				onNews(&Update{Claude: r.Claude}, nil)
				continue
			}
			if r.Ask != nil {
				onNews(&Update{Ask: r.Ask}, nil)
				continue
			}
			k.mu.Lock()
			w := k.waiting[r.ID]
			delete(k.waiting, r.ID)
			k.mu.Unlock()
			if w != nil {
				w <- &r
			}
		}
		c.Close()
		k.mu.Lock()
		k.err = ErrLost
		for id, w := range k.waiting {
			delete(k.waiting, id)
			close(w)
		}
		k.mu.Unlock()
		onLost()
	}()
	hello.Do, hello.Protocol = "hello", Protocol
	r, err := k.Call(hello)
	if err == nil && r.Hops != len(hello.To) {
		err = ErrOldHub
	}
	if err != nil {
		c.Close()
		return nil, nil, err
	}
	k.code = r.Code
	k.Build, k.Vaults, k.Icons, k.Lists, k.Moves, k.Projects, k.Notices, k.Updates, k.Groups = r.Build, r.Vaults, r.Icons, r.Keeps, r.Moves, r.Projects, r.Notes, r.Updates, r.Groups
	return k, r, nil
}

// Call asks the server for something and waits for the answer.
func (k *Client) Call(c Call) (*Reply, error) {
	w := make(chan *Reply, 1)
	k.mu.Lock()
	if k.err != nil {
		k.mu.Unlock()
		return nil, k.err
	}
	k.nextID++
	c.ID = k.nextID
	if c.Key != "" {
		c.From = cmp.Or(c.From, ThisDevice())
	}
	k.waiting[c.ID] = w
	data, err := json.Marshal(c)
	if err == nil {
		_, err = k.c.Write(append(data, '\n'))
	}
	if err != nil {
		delete(k.waiting, c.ID)
		k.mu.Unlock()
		return nil, err
	}
	k.mu.Unlock()
	r, ok := <-w
	if !ok {
		return nil, ErrLost
	}
	if r.Error != "" {
		return nil, errors.New(r.Error)
	}
	return r, nil
}

// check closes the connection once the server gives no answer: a computer that sleeps, or left the
// network, says nothing of it.
func (k *Client) check(every, most time.Duration) {
	for {
		time.Sleep(every)
		late := time.AfterFunc(most, k.Close)
		k.Call(Call{Do: "ping"})
		late.Stop()
		k.mu.Lock()
		over := k.err != nil
		k.mu.Unlock()
		if over {
			return
		}
	}
}

func (k *Client) Close() { k.c.Close() }
