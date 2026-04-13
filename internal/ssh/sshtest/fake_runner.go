package sshtest

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// FakeCall records a single invocation.
type FakeCall struct {
	Name string
	Args []string
}

func (c FakeCall) String() string {
	return c.Name + " " + strings.Join(c.Args, " ")
}

// FakeRunner records all invocations and returns canned
// responses. Exported for cross-package test use.
type FakeRunner struct {
	Calls []FakeCall

	RunOutput      map[string][]byte
	RunErr         map[string]error
	InteractiveErr map[string]error
	StartErr       map[string]error
}

func NewFakeRunner() *FakeRunner {
	return &FakeRunner{
		RunOutput:      make(map[string][]byte),
		RunErr:         make(map[string]error),
		InteractiveErr: make(map[string]error),
		StartErr:       make(map[string]error),
	}
}

func (f *FakeRunner) record(name string, args []string) {
	f.Calls = append(f.Calls, FakeCall{
		Name: name,
		Args: args,
	})
}

func (f *FakeRunner) key(
	name string, args []string,
) string {
	parts := append([]string{name}, args...)
	return strings.Join(parts, " ")
}

func (f *FakeRunner) Run(
	ctx context.Context, name string, args ...string,
) ([]byte, error) {
	f.record(name, args)
	k := f.key(name, args)
	if err, ok := f.RunErr[k]; ok {
		return f.RunOutput[k], err
	}
	if out, ok := f.RunOutput[k]; ok {
		return out, nil
	}
	out := f.RunOutput[name]
	err := f.RunErr[name]
	if out != nil || err != nil {
		return out, err
	}
	return nil, nil
}

func (f *FakeRunner) Interactive(
	ctx context.Context, name string, args ...string,
) error {
	f.record(name, args)
	k := f.key(name, args)
	if err, ok := f.InteractiveErr[k]; ok {
		return err
	}
	return f.InteractiveErr[name]
}

type fakeCloser struct{}

func (fakeCloser) Close() error { return nil }

func (f *FakeRunner) Start(
	ctx context.Context, name string, args ...string,
) (io.Closer, error) {
	f.record(name, args)
	k := f.key(name, args)
	if err, ok := f.StartErr[k]; ok {
		return nil, err
	}
	if err, ok := f.StartErr[name]; ok {
		return nil, err
	}
	return fakeCloser{}, nil
}

// LastCall returns the most recent recorded call.
func (f *FakeRunner) LastCall() FakeCall {
	if len(f.Calls) == 0 {
		return FakeCall{}
	}
	return f.Calls[len(f.Calls)-1]
}

// FindCall returns the first call matching the prefix.
func (f *FakeRunner) FindCall(prefix string) (
	FakeCall, error,
) {
	for _, c := range f.Calls {
		if strings.HasPrefix(c.String(), prefix) {
			return c, nil
		}
	}
	return FakeCall{}, fmt.Errorf(
		"no call matching prefix %q", prefix,
	)
}
