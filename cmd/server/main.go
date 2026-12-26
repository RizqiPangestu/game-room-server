// Command server runs the game room server: one WebSocket server, with a hub for each game plugin.
//
// Settings (read from a .env file in the working directory first, then from environment variables):
//
//	PORT                          Port to listen on. Default 8787. Render sets it.
//	ALLOWED_ORIGINS               Websites that may connect, comma-separated, e.g. "https://example.com".
//	                              Empty: any (local play).
//	WORDBOUND_SHEET_WEBAPP_URL    Wordbound accounts sheet (Apps Script Web App). Empty: guests only, no gold matches.
//	WORDBOUND_SHEET_TOKEN         Token for that sheet. Also signs session tokens, so it must be the one logins are made with.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/adapter/accountapi"
	"github.com/RizqiPangestu/game-room-server/internal/adapter/sheets"
	"github.com/RizqiPangestu/game-room-server/internal/adapter/websocket"
	"github.com/RizqiPangestu/game-room-server/internal/core/account"
	"github.com/RizqiPangestu/game-room-server/internal/core/lobby"
	"github.com/RizqiPangestu/game-room-server/internal/games/snackrumble"
	"github.com/RizqiPangestu/game-room-server/internal/games/wordbound"
)

func main() {
	port := getenv("PORT")
	if port == "" {
		port = "8787"
	}

	origins := parseOrigins(getenv("ALLOWED_ORIGINS"))

	// Each game is a plugin with its own hub, on its own path. To add a game, make its hub here and mount it
	// on "/" + its ID. The first game also serves every other path.
	accounts := sheets.New[wordbound.Save](getenv("WORDBOUND_SHEET_WEBAPP_URL"), getenv("WORDBOUND_SHEET_TOKEN"))
	game, err := wordbound.New(wordbound.Defaults, accounts)
	if err != nil {
		log.Fatal(err)
	}

	hub, err := lobby.New(lobby.Defaults, game)
	if err != nil {
		log.Fatal(err)
	}

	snackRumble := snackrumble.New(snackrumble.Defaults)
	snackRumbleHub, err := lobby.New(lobby.Defaults, snackRumble)
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", websocket.Handler(hub, origins))
	mux.Handle("/"+snackRumble.ID(), websocket.Handler(snackRumbleHub, origins))
	// The account API for Wordbound's website: sign up, log in, load and save the adventure.
	mux.Handle("/"+game.ID()+"/account", accountapi.Handler(account.New(accounts), origins))
	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	sites := strings.Join(origins, ", ")
	if sites == "" {
		sites = "any"
	}

	accountsOn := "off"
	if accounts.Enabled() {
		accountsOn = wordbound.ID
	}

	log.Printf("Game room server on port %s; games: %s, %s; allowed sites: %s; accounts: %s", port, game.ID(), snackRumble.ID(), sites, accountsOn)

	// Hosts send SIGTERM before they stop an instance.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)
	<-stop
	hub.Stop()
	snackRumbleHub.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	_ = srv.Shutdown(ctx)
	<-ctx.Done()
}

func parseOrigins(raw string) []string {
	var out []string
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimSuffix(strings.TrimSpace(o), "/"); o != "" {
			out = append(out, o)
		}
	}

	return out
}
