package main

import (
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestSingleInstanceOptionsForwardSecondLaunchArgs(t *testing.T) {
	received := make(chan []string, 1)
	options := newSingleInstanceOptions(func(args []string) { received <- args })

	if options.UniqueID == "" {
		t.Fatal("UniqueID must not be empty, Wails refuses to lock without it")
	}
	options.OnSecondInstanceLaunch(application.SecondInstanceData{Args: []string{"npc-gui.exe", "--hidden"}})

	select {
	case args := <-received:
		if len(args) != 2 || args[1] != "--hidden" {
			t.Fatalf("unexpected args: %v", args)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("second launch callback was not invoked")
	}
}

func TestSingleInstanceCallbackDoesNotBlockSender(t *testing.T) {
	release := make(chan struct{})
	options := newSingleInstanceOptions(func([]string) { <-release })
	defer close(release)

	returned := make(chan struct{})
	go func() {
		options.OnSecondInstanceLaunch(application.SecondInstanceData{})
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(2 * time.Second):
		t.Fatal("OnSecondInstanceLaunch blocked on a slow handler")
	}
}
