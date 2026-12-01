package main

import "github.com/wailsapp/wails/v3/pkg/application"

// Matches the Windows manifest assembly identity so the mutex name stays stable across releases.
const singleInstanceID = "com.nps.client"

// newSingleInstanceOptions builds the Wails single-instance settings. The callback is dispatched on its
// own goroutine because the Windows message window blocks once its one-slot buffer fills, and showing a
// window needs the same main thread that would be stuck in that wait.
func newSingleInstanceOptions(onSecondLaunch func(args []string)) *application.SingleInstanceOptions {
	return &application.SingleInstanceOptions{
		UniqueID: singleInstanceID,
		OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
			go onSecondLaunch(data.Args)
		},
	}
}
