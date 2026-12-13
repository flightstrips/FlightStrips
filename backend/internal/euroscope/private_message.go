package euroscope

import (
	"context"
	"time"

	"FlightStrips/internal/shared"
	es "FlightStrips/pkg/events/euroscope"
	fe "FlightStrips/pkg/events/frontend"

	"github.com/google/uuid"
)

func (b *commandBinding) SendPrivateMessageWithResult(event es.SendPrivateMessageEvent, deliver func(fe.PrivateMessageResultEvent)) error {
	if err := b.Validate(); err != nil {
		return err
	}
	if !b.client.privateMessageResults.Load() {
		return shared.RejectAction("Update the EuroScope plugin to send holding EAT messages")
	}
	// Give each browser request its own reply on the captured plugin membership.
	browserID := event.RequestId
	event.RequestId = uuid.NewString()
	key := "private:" + event.RequestId
	now := time.Now()
	b.client.executionMu.Lock()
	for id, request := range b.client.executions {
		if now.After(request.deadline) {
			delete(b.client.executions, id)
		}
	}
	if len(b.client.executions) >= maxPendingExecutions {
		b.client.executionMu.Unlock()
		return shared.RejectAction("Too many pending plugin requests")
	}
	if b.client.executions == nil {
		b.client.executions = make(map[string]commandExecution)
	}
	b.client.executions[key] = commandExecution{
		callsign: event.Callsign, response: es.PrivateMessageResult, deadline: now.Add(executionLifetime),
		deliverPrivate: func(result fe.PrivateMessageResultEvent) {
			result.RequestID = browserID
			deliver(result)
		},
	}
	b.client.executionMu.Unlock()
	if err := b.enqueue(event); err != nil {
		b.client.executionMu.Lock()
		delete(b.client.executions, key)
		b.client.executionMu.Unlock()
		return err
	}
	return nil
}

// The caller holds executionMu.
func (c *Client) privateMessageExecution(event *es.PrivateMessageResultEvent) (commandExecution, bool) {
	request, ok := c.executions["private:"+event.RequestId]
	return request, ok && request.response == es.PrivateMessageResult && request.callsign == event.Callsign && time.Now().Before(request.deadline)
}

func handlePrivateMessageResult(_ context.Context, client *Client, message Message) error {
	var event es.PrivateMessageResultEvent
	if err := message.ProtoUnmarshal(&event); err != nil {
		return err
	}
	client.executionMu.Lock()
	request, ok := client.privateMessageExecution(&event)
	if ok {
		delete(client.executions, "private:"+event.RequestId)
	}
	client.executionMu.Unlock()
	if !ok {
		return shared.RejectAction("private message result does not match membership request")
	}
	request.deliverPrivate(fe.PrivateMessageResultEvent{Callsign: event.Callsign, Queued: event.Queued, Error: event.Error})
	return nil
}
