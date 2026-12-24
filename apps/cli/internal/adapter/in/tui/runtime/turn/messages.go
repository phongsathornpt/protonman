package turn

import "github.com/phongsathornpt/protonman/apps/cli/internal/app"

type Delta struct {
	Event app.Event
}

type EventsClosed struct{}

type Done struct {
	Result app.Result
	Err    error
}
