package main

import (
	"context"
	"fmt"
	"time"
)

const (
	trayTitle           = "NPS 客户端"
	trayTooltipInterval = 5 * time.Second
)

// trayTooltip stays well under the 127 UTF-16 unit limit of a Windows notify-icon tip.
func trayTooltip(connected, total int) string {
	if total <= 0 {
		return trayTitle + " - 暂无客户端"
	}
	return fmt.Sprintf("%s - 已连接 %d/%d", trayTitle, connected, total)
}

// countConnected relies on ShortClient.Status as the single source of truth for connection state,
// the same field the frontend renders.
func countConnected(clients []ShortClient) (connected, total int) {
	for _, client := range clients {
		if client.Status == "connected" {
			connected++
		}
	}
	return connected, len(clients)
}

// connectedClients is the only place the tray reads client state, so a change in state semantics
// needs adapting here and nowhere else.
func (a *App) connectedClients() (connected, total int, ok bool) {
	clients, err := a.GetShortcuts()
	if err != nil {
		return 0, 0, false
	}
	connected, total = countConnected(clients)
	return connected, total, true
}

// runTooltipUpdater polls because state changes happen deep in the client goroutines with no event
// to subscribe to. apply is skipped when the text is unchanged since each call is a shell API round trip.
func runTooltipUpdater(ctx context.Context, interval time.Duration, fetch func() (connected, total int, ok bool), apply func(text string)) {
	last := ""
	refresh := func() {
		connected, total, ok := fetch()
		if !ok {
			return
		}
		if text := trayTooltip(connected, total); text != last {
			apply(text)
			last = text
		}
	}

	refresh()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			refresh()
		}
	}
}
