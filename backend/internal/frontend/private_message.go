package frontend

import (
	"context"
	"regexp"
	"strings"

	"FlightStrips/internal/shared"
	es "FlightStrips/pkg/events/euroscope"
	fe "FlightStrips/pkg/events/frontend"
)

var controllerMessageCallsign = regexp.MustCompile(`^[A-Z0-9]+(?:_+[A-Z0-9]+)+$`)

func handleSubmitPrivateMessage(ctx context.Context, client *Client, message Message) error {
	var req fe.SubmitPrivateMessageEvent
	if err := message.JsonUnmarshal(&req); err != nil {
		return err
	}
	if req.RequestID == "" || len(req.RequestID) > 128 {
		return shared.RejectAction("Invalid private message request ID")
	}
	reject := func(reason string) error {
		client.Enqueue(fe.PrivateMessageResultEvent{RequestID: req.RequestID, Callsign: req.Callsign, Error: reason})
		return nil
	}
	if !controllerMessageCallsign.MatchString(req.Callsign) || strings.TrimSpace(req.Message) == "" ||
		len(req.Message) > 1000 || strings.ContainsAny(req.Message, "\r\n\x00") {
		return reject("Invalid controller callsign or private message")
	}
	binding, human := shared.HumanCommand(ctx)
	sender, supported := binding.(interface {
		SendPrivateMessageWithResult(es.SendPrivateMessageEvent, func(fe.PrivateMessageResultEvent)) error
	})
	if !human || !supported {
		return reject("The connected EuroScope plugin cannot report private message status")
	}
	identity := client.messageIdentity(ctx)
	event := es.SendPrivateMessageEvent{Callsign: req.Callsign, Message: req.Message, RequestId: req.RequestID}
	if err := sender.SendPrivateMessageWithResult(event, func(result fe.PrivateMessageResultEvent) {
		if client.identitySnapshot() == identity {
			client.Enqueue(result)
		}
	}); err != nil {
		return reject(err.Error())
	}
	return nil
}
