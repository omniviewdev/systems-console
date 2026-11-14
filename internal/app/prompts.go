// Package app composes the console's terminal, connections, and native views.
package app

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/omniviewdev/systems-console/internal/sshauth"
)

type promptResponse struct {
	err   error
	value string
}

type promptRequest struct {
	ctx    context.Context
	reply  chan promptResponse
	prompt sshauth.Prompt
}

// promptBroker passes secrets directly between the terminal model and SSH auth.
// No prompt response enters configuration, logs, command arguments, or history.
type promptBroker struct {
	ctx      context.Context
	requests chan promptRequest
}

func newPromptBroker(ctx context.Context) *promptBroker {
	return &promptBroker{ctx: ctx, requests: make(chan promptRequest, 1)}
}

func (broker *promptBroker) Ask(ctx context.Context, prompt sshauth.Prompt) (string, error) {
	request := promptRequest{ctx: ctx, reply: make(chan promptResponse, 1), prompt: prompt}
	select {
	case broker.requests <- request:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-broker.ctx.Done():
		return "", broker.ctx.Err()
	}
	select {
	case response := <-request.reply:
		return response.value, response.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-broker.ctx.Done():
		return "", broker.ctx.Err()
	}
}

func (broker *promptBroker) wait() tea.Cmd {
	return func() tea.Msg {
		select {
		case request := <-broker.requests:
			return request
		case <-broker.ctx.Done():
			return nil
		}
	}
}

func (request *promptRequest) respond(value string, err error) {
	if request == nil {
		return
	}
	select {
	case request.reply <- promptResponse{value: value, err: err}:
	default:
	}
}

func cancelledPrompt() error {
	return context.Canceled
}

func (model *Model) waitPrompt() tea.Cmd {
	if model.waitingPrompt {
		return nil
	}
	model.waitingPrompt = true
	return model.broker.wait()
}
