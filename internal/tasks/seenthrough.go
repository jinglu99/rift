package tasks

import (
	"context"

	"rift/internal/protocol"
)

// seenThrough is ctx for what an agent has Rift do: done to the end once begun, though the agent may be ended meanwhile,
// or another task would be left half told (decision 0274). Waiting for an answer, and cleaning, which looks after each
// task whether to go on, still end with whoever asked.
func seenThrough(ctx context.Context, action protocol.HubAction) context.Context {
	if action == protocol.HubAsk || action == protocol.HubClean {
		return ctx
	}
	return context.WithoutCancel(ctx)
}
