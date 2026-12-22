package catalog

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	E "github.com/sagernet/sing/common/exceptions"

	"golang.org/x/sync/errgroup"
)

type Group struct {
	Title string
	Items []Item
}

type Item struct {
	Key   [2]uint16
	Count int
	Data  []byte
}

func Samples() []Item {
	return []Item{{Key: [2]uint16{0, 65535}, Count: 7, Data: []byte{0, 128, 255}}}
}

func Update(groups []Group, delta int) ([]Group, error) {
	if len(groups) == 0 {
		return nil, E.New("missing groups")
	}
	for _, group := range groups {
		for i := range group.Items {
			group.Items[i].Count += delta
		}
	}
	return append(groups, Group{Title: "空"}), nil
}

func Fetch(ctx context.Context, groups []Group, delta int) ([]Group, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return Update(groups, delta)
}

var waiting atomic.Int64

func Wait(ctx context.Context) error {
	waiting.Add(1)
	defer waiting.Add(-1)
	<-ctx.Done()
	return ctx.Err()
}

func Waiting() bool {
	return waiting.Load() > 0
}

func Check(ctx context.Context) error {
	return ctx.Err()
}

type Formatter interface {
	Format(group Group) (string, error)
	Notify(title string)
}

type Store struct {
	Label     string
	formatter Formatter
	mu        sync.Mutex
	groups    []Group
	changed   chan struct{}
}

func NewStore(formatter Formatter) *Store {
	return &Store{formatter: formatter, changed: make(chan struct{})}
}

func (s *Store) Put(group Group) (string, error) {
	title, err := s.formatter.Format(group)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.groups = append(s.groups, group)
	close(s.changed)
	s.changed = make(chan struct{})
	s.mu.Unlock()
	s.formatter.Notify(title)
	return title, nil
}

func (s *Store) Groups() []Group {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.groups)
}

func (s *Store) Refresh(ctx context.Context, group Group) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return s.Put(group)
}

func (s *Store) WaitForUpdate(ctx context.Context) error {
	s.mu.Lock()
	changed := s.changed
	s.mu.Unlock()
	waiting.Add(1)
	defer waiting.Add(-1)
	select {
	case <-changed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Store) Aliases(ctx context.Context, count int) ([]*Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return slices.Repeat([]*Store{s}, count), nil
}

func (s *Store) Same(other *Store) bool {
	return s == other
}

func (s *Store) Find(title string) *Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, group := range s.groups {
		if group.Title == title {
			return s
		}
	}
	return nil
}

type TitleIterator interface {
	Next() string
	HasNext() bool
}

type titles []Group

func (t *titles) Next() string {
	title := (*t)[0].Title
	*t = (*t)[1:]
	return title
}

func (t *titles) HasNext() bool { return len(*t) > 0 }

func (s *Store) Titles() TitleIterator {
	t := titles(s.Groups())
	return &t
}

type Selection interface {
	Select(titles TitleIterator) (*Store, error)
	Formatter() Formatter
}

func Choose(selection Selection, store *Store) (string, error) {
	selected, err := selection.Select(store.Titles())
	if err != nil {
		return "", err
	}
	if selected == nil {
		return "", E.New("no selection")
	}
	groups := selected.Groups()
	if len(groups) == 0 {
		return "", E.New("empty selection")
	}
	formatter := selection.Formatter()
	if formatter == nil {
		return "", E.New("missing formatter")
	}
	return formatter.Format(groups[0])
}

type Preferences struct {
	Label string
	Limit int32
}

func (s *Store) Apply(prefs *Preferences) {
	s.Label = prefs.Label
}

type Resolver interface {
	Resolve(ctx context.Context, title string) (string, error)
	Hold(ctx context.Context) error
}

func ResolveAll(ctx context.Context, resolver Resolver, titles []string) ([]string, error) {
	results := make([]string, len(titles))
	g, ctx := errgroup.WithContext(ctx)
	for i, title := range titles {
		g.Go(func() error {
			resolved, err := resolver.Resolve(ctx, title)
			if err != nil {
				return err
			}
			results[i] = resolved
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return results, nil
}

func Hold(ctx context.Context, resolver Resolver) error {
	waiting.Add(1)
	defer waiting.Add(-1)
	return resolver.Hold(ctx)
}
