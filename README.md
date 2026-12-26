# game-room-server

One WebSocket server for all of my multiplayer games. Players create a room, share its 5-letter code, and
play. The server keeps the rules, so nobody can cheat from the browser.

It's written in Go with a hexagonal (ports and adapters) layout: the core knows only about rooms and
connections, and every game is a plugin. The first game is **Wordbound PvP**, moved here from the
portfolio's `server/wordbound-pvp` (TypeScript). Browsers talk to it exactly as before.

## How it fits together

```mermaid
flowchart LR
    browser["Browser"]
    ws["adapter/websocket<br/>(driving adapter)"]
    lobby["core/lobby<br/>(the core)"]
    game["games/wordbound<br/>(a plugin)"]
    sheets["adapter/sheets<br/>(driven adapter)"]
    sheet[("Google Sheet")]

    browser -- WebSocket --> ws
    ws -- port.Conn --> lobby
    lobby -- "port.Game / port.Room" --> game
    game -- port.Client --> lobby
    game -- port.Accounts --> sheets
    sheets --> sheet
```

| Folder | What it is |
|---|---|
| `internal/core/port` | The interfaces: `Game`, `Room`, `Client`, `Conn`, `Accounts`. Nothing depends on a concrete type. `Game`, `Room`, `Message` and `Accounts` are generic: each game picks its own types for a message body, a player profile and a saved game. |
| `internal/core/lobby` | The core. A `Hub` runs one game: it accepts connections, hands out room codes, and routes create, join and rejoin. It checks the protocol version and enforces the limits: rooms, connections, messages per 5 s and wrong codes. It drops silent and dead connections, and closes every room on shutdown. It knows no game. |
| `internal/adapter/websocket` | HTTP and WebSocket (gorilla/websocket). It checks the site (`Origin`), answers plain HTTP with a status line, and turns each socket into a lobby session. |
| `internal/adapter/sheets` | Player accounts in the Wordbound Google Sheet, with the same requests and the same session tokens as the website had. |
| `internal/core/account` | Wordbound accounts: sign-up, login, load and save, with the checks on names, passwords and saves. |
| `internal/adapter/accountapi` | The HTTP account API the game calls (`POST /wordbound/account`): CORS for `ALLOWED_ORIGINS`, the same JSON answers as the website's old `/api/wordbound/account`. |
| `internal/games/wordbound` | The Wordbound plugin: rules, word lists, rooms, messages, and reading a saved adventure. |
| `internal/games/snackrumble` | The Snack Rumble plugin: up to six players, same minigame and seed each round, points by place. Minigames run on the players' devices, which report their own scores, so the room only limits them. |
| `cmd/server` | Wires it all up from a `.env` file and environment variables. |

Each game has its own hub, mounted on its own path in `cmd/server/main.go`. Snack Rumble
is on `/snackrumble`. Wordbound serves every other path, including `/`, so the website's current address keeps working. The Wordbound
account API is on `/wordbound/account`.

## Messages

### The connection

A browser opens one WebSocket to the server and keeps it open for the whole visit. With plain HTTP, the
server can only answer a request. Over a WebSocket either side can send at any time, so the server can tell a
player about the other player's move right away.

- **Address:** `ws://` locally and `wss://` (encrypted) in production. The URL path picks the game.
- **Handshake:** the browser sends an HTTP request asking to upgrade to WebSocket. The adapter checks its
  `Origin` against `ALLOWED_ORIGINS` (401 if the site isn't allowed), then upgrades.
- **Format:** each message is one JSON object in a text frame, at most 4 KB. Its `type` field says what it is.

### What a browser sends

Browsers send what they **want** to do, never the result. The game checks each request and decides what
happens, so a modified browser can't cheat. `Game.Parse` checks every field first. A malformed message gets
`badRequest` and never reaches a room.

| Kind | Handled by | Messages |
|---|---|---|
| **Entry** | The core, which calls `Game.LoadPlayer`, `Game.NewRoom`, `Room.Join` and `Room.Rejoin` | `create`, `join` (with `code`) and `rejoin` (with `code` and `token`). Each has `v`, the game's protocol version, which must equal `Game.Protocol`. A logged-in player adds `auth: { username, token }`, and the game reads their account before letting them in. |
| **Everything else** | The player's room, through `Room.Handle(seat, message)` | Defined by each game. Wordbound's are in `internal/games/wordbound/protocol.go`. |

### How a message reaches the other players

The core never forwards one player's message to another player. Only the room holds the game's state:

1. The room gets the message through `Room.Handle`.
2. It applies its rules and updates its state.
3. It calls `Client.Send` for each seated player, with only what that seat may see. That way secrets, such as
   another player's hand, never leave the server.

```mermaid
sequenceDiagram
    participant A as Browser A
    participant S as Server (core + room)
    participant B as Browser B

    A->>S: create
    S-->>A: room code (via Client.Send)
    Note over A,B: A shares the 5-letter code with B outside the game
    B->>S: join + code
    S-->>A: new room state
    S-->>B: new room state
    A->>S: a game action
    S->>S: Room.Handle applies the rules
    S-->>A: room state as seat 0 sees it
    S-->>B: room state as seat 1 sees it
```

Inside the server, each incoming message takes this path:

```mermaid
flowchart TD
    in["Browser sends JSON"] --> recv["adapter/websocket reads it<br/>Session.Receive"]
    recv --> rate{"Over 30 messages<br/>in 5 s?"}
    rate -- yes --> drop["Close connection (1008)"]
    rate -- no --> parse{"Game.Parse ok?"}
    parse -- no --> bad["error: badRequest"]
    parse -- yes --> entry{"Entry message?"}
    entry -- yes --> core["Core: check version, load account,<br/>find or create room,<br/>Room.Join / Room.Rejoin"]
    entry -- no --> handle["Room.Handle(seat, message)"]
    handle --> rules["Room applies its rules<br/>and updates its state"]
    rules --> s0["Client.Send(view for seat 0)"]
    rules --> s1["Client.Send(view for seat 1)"]
    s0 --> outA["Browser A"]
    s1 --> outB["Browser B"]
```

`Client.Send` only queues the message, so a room can call it while holding its lock. The adapter writes each
connection's queue in order from one goroutine. A connection that falls 256 messages behind is dropped.

### What the server sends

- **Game messages:** anything a room passes to `Client.Send`, usually the room's state after each change.
- **Core errors:** `{ "type": "error", "error": "version" | "badRequest" | "noRoom" | "roomFull" | "serverFull" | "account" }`.
- **Core messages:** `{ "type": "ping" }` every 10 s, and `{ "type": "bye", "reason": "..." }` before the
  server closes a connection (from `Client.Bye`, or `"restart"` on shutdown).

The core also closes a connection that doesn't answer pings, that isn't in a room within 15 s, or that tries
8 wrong room codes.

## Adding a game

1. Make a package under `internal/games/<id>`.
2. Implement `port.Game[BodyT, ProfileT]`:
   - `BodyT` is the game's message body, e.g. an interface that each message type implements. `ProfileT` is what
     `LoadPlayer` reads about a logged-in player; guests get its zero value.
   - `ID`, `Title` and `Protocol`.
   - `Parse`: check every field, and mark create, join and rejoin messages with a `port.Entry`.
   - `LoadPlayer`: return `false` if the game's accounts aren't enabled.
   - Its constructor returns an error if an interface it needs (such as its accounts) is nil.
   - `NewRoom`.
3. Implement `port.Room[BodyT, ProfileT]`: `Join`, `Rejoin`, `Disconnect`, `Handle` and `Close`.
   - These are called from many goroutines, so guard the room with a mutex.
   - Never block. `client.Send` and `client.Bye` only queue, so they're safe to call.
   - Call the `closed` callback passed to `NewRoom` exactly once, when the room is done.
4. In `cmd/server/main.go`, build the game with its own adapters (for example its own accounts sheet), make its hub with `lobby.New`, and mount `websocket.Handler(hub, origins)` on `/<id>`.
5. Point the game's browser at `wss://<host>/<id>`.

`internal/core/lobby/hub_test.go` has a 100-line "echo" game that shows the minimum.

## Settings

Each setting is read from a `.env` file in the working directory first, then from the environment. An
empty value in `.env` counts as unset. `.env` is git-ignored, so on Render the dashboard values are used.

| Variable | Default | Notes |
|---|---|---|
| `PORT` | `8787` | Render sets it. |
| `ALLOWED_ORIGINS` | empty: any site | Websites that may connect or call the account API, comma-separated, e.g. `https://example.com`. Set it in production. |
| `WORDBOUND_SHEET_WEBAPP_URL` | empty: guests only | Wordbound accounts (Apps Script Web App). |
| `WORDBOUND_SHEET_TOKEN` | | The Web App's token. It also signs session tokens, so changing it logs everyone out. |

Limits and timings are in `lobby.Defaults` and `wordbound.Defaults`.

## Run it locally

```sh
go run ./cmd/server                       # ws://localhost:8787, guests only
WORDBOUND_SHEET_WEBAPP_URL=... WORDBOUND_SHEET_TOKEN=... go run ./cmd/server   # with accounts
```

Or put the settings in a `.env` file next to where you run it:

```sh
WORDBOUND_SHEET_WEBAPP_URL=https://script.google.com/macros/s/.../exec
WORDBOUND_SHEET_TOKEN=...
```

The game (game-wordbound) finds the server on port 8787 by itself in development. For a build, set its
`GAME_SERVER_URL`.

## Tests

```sh
go test ./...          # everything
go test -race ./...    # also checks for data races
```

- `games/wordbound`:
  - the rules, ported from `match.test.ts`
  - message checks
  - reading a player's save
  - `TestSameResultsAsReference`: plays 250 words and compares damage, healing, poison and charms with numbers made by the reference (TypeScript) rules (`testdata/reference-words.csv`)
- `core/lobby`: the core with a fake game and fake connections.
- `core/account`: the checks on usernames, passwords and saves.

Adapters (`internal/adapter/...`) have no unit tests, by design, except `accountapi`: it checks, with a fake Apps Script, that tokens and answers are exactly what the website gave, so moving accounts here logs nobody out.

## Deploy on Render

1. Push this repository to GitHub.
2. In the Render dashboard, choose **New → Blueprint** and pick the repository. `render.yaml` creates a free web service in Singapore.
3. Fill in `ALLOWED_ORIGINS`, plus the two `WORDBOUND_SHEET_*` values if you want accounts and gold matches.
4. When it's live, build the game with `GAME_SERVER_URL=https://<service>.onrender.com`, and put the game's address in `ALLOWED_ORIGINS`.

The build runs every test first, so a failing test stops the deploy.

Things to know about the free plan:
- The service sleeps after 15 minutes without HTTP requests or WebSocket messages. The first player after that waits about a minute while it starts.
- Rooms live in memory, so a restart ends the matches in progress. Players are told `restart`.
- Run one instance only: rooms aren't shared between instances.

## Differences from the TypeScript server

Browsers see the same messages, with the same fields in the same order. Only these edge cases differ:

- A save with a charm rank or pet level outside 1–3 is read without that charm or pet. The old server would crash on a bad pet level, and a bad charm rank made the charm trigger every time.
- Each game has its own hub, so both limits apply per game: 200 rooms and 450 connections. With one game, this is the same as before.
- A connection that falls 256 messages behind is dropped, so a stuck browser can't use up the server's memory.
- Nicknames aren't Unicode-normalised: an accent typed as a separate mark stays separate, and each one counts towards the 14-character limit. Room codes are upper-cased with Go's simple case mapping, so `ß` is dropped instead of becoming `SS`.
- Usernames and tokens that are too long are cut by bytes, not UTF-16 units. Valid ones are plain ASCII, so they're never cut.
- Messages are read strictly. A field with the wrong JSON type gets `badRequest`, even in a message type that doesn't use that field. For example, a malformed `auth` is refused instead of counting as a guest, and `v` must be a whole number. A login without a token is tried, and fails with `account`.
- Tile IDs in a `word` message only need to be whole numbers. There is no JavaScript safe-integer limit.
- Only saves at version 7 are read. Older saves aren't upgraded, because no accounts existed before this server.
- A save is checked only for what PvP uses: `version`, `hero`, `gold`, `charms`, `equipped`, `pets` and `pet`. `stage` and `progress` aren't checked. An unknown or unowned pet is left out instead of refusing the save. Any of those fields with the wrong JSON type makes the save unreadable.
