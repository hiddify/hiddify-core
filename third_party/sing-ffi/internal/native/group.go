package native

import (
	"context"
	"runtime"
	"strconv"

	"golang.org/x/sync/errgroup"
)

type Group struct {
	*errgroup.Group
	slots chan string
}

func NewGroup(ctx context.Context, count int) (*Group, context.Context) {
	procs := runtime.GOMAXPROCS(0)
	workers := min(count, 2, max(1, procs/2))
	group, ctx := errgroup.WithContext(ctx)
	slots := make(chan string, workers)
	for i := range workers {
		slots <- strconv.Itoa((procs + workers - 1 - i) / workers)
	}
	return &Group{group, slots}, ctx
}

func (g *Group) Go(run func(procs string) error) {
	procs := <-g.slots
	g.Group.Go(func() error {
		defer func() { g.slots <- procs }()
		return run(procs)
	})
}
