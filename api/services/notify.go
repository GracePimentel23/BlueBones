// api/services/notify.go
//
// Tells the Node service "game updated" or "challenge received" over
// /internal/notify, using the shared secret. It doesn't wait for an answer:
// if Node is down, browsers catch up by polling.

package services

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"time"
)

// Notifier sends events to the node websocket service, which passes them to
// the right players. it's fire and forget, if node is down the clients still
// catch up by polling
type Notifier struct {
	url    string
	secret string
	client *http.Client
}

// NewNotifier points at node's /internal/notify and gives up after 3 seconds
func NewNotifier(chatURL, secret string) *Notifier {
	return &Notifier{
		url:    chatURL + "/internal/notify",
		secret: secret,
		client: &http.Client{Timeout: 3 * time.Second},
	}
}

type notifyBody struct {
	UserIDs         []int  `json:"userIds,omitempty"`
	Type            string `json:"type,omitempty"`
	Data            any    `json:"data,omitempty"`
	RefreshPresence bool   `json:"refreshPresence,omitempty"`
}

// Send sends one event to these users
func (n *Notifier) Send(userIDs []int, eventType string, data any) {
	n.post(notifyBody{UserIDs: userIDs, Type: eventType, Data: data})
}

// RefreshPresence tells node to resend the lobby player list (like when a
// game starts or ends and statuses change)
func (n *Notifier) RefreshPresence() {
	n.post(notifyBody{RefreshPresence: true})
}

// post sends the event in the background so a slow or stopped node never
// holds up the api request. it only logs if it fails
func (n *Notifier) post(body notifyBody) {
	go func() {
		buf, err := json.Marshal(body)
		if err != nil {
			log.Printf("notify: marshal: %v", err)
			return
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.url, bytes.NewReader(buf))
			if err != nil {
				log.Printf("notify: %v", err)
				return
			} else {
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Internal-Secret", n.secret)
				resp, err := n.client.Do(req)
				if err != nil {
					log.Printf("notify: socket service unreachable: %v", err)
					return
				} else {
					resp.Body.Close()
					if resp.StatusCode >= 300 {
						log.Printf("notify: socket service returned %d", resp.StatusCode)
					}
				}
			}
		}
	}()
}
