# Bluebones

A two-player dominoes game for the browser. You make an account, see who's online in the lobby, challenge someone, and play a game of double-six dominoes against them in real time. There's chat in the lobby and a private chat in each game.

Live: https://bluebones.webdev.gccis.rit.edu

## Stack

- **Go**: the main server. Serves the pages and the REST API, and handles the game rules and all the security checks. It's the only part the browser talks to directly.
- **Node.js** (`ws` + `mysql2`): the WebSocket service for chat, who's online, and live game updates. It only listens on 127.0.0.1, and Go forwards `/ws` to it.
- **MySQL 8**: stores everything (users, sessions, tokens, games, tiles, moves, chat, stats) in 10 tables.
- **Front end**: plain JavaScript, with an SVG game board. No framework.

## Running it locally

You need Go 1.22+, Node 20.12+ and MySQL 8.

1. Set up the database (run these as root, in this order):
   ```bash
   mysql -u root -p < db/schema.sql
   mysql -u root -p < db/seed.sql
   ```
   Change the password in `db/app_user.sql`, then run:
   ```bash
   mysql -u root -p < db/app_user.sql
   ```
2. Copy `.env.example` to `.env`. Put the same database password in `DB_PASSWORD`, and fill in the two secrets with:
   ```bash
   openssl rand -hex 32
   ```
3. Install the chat service's packages:
   ```bash
   cd chat && npm ci && cd ..
   ```
4. Start both servers from the project folder, each in its own terminal:
   ```bash
   node chat/server.js
   ```
   ```bash
   go run ./api
   ```
5. Open http://localhost:8080

## Folders

| Folder | What's in it |
|---|---|
| `api/` | The Go server. A request goes through `middleware` → `handlers` → `services` → `rules` → `repo`. |
| `api/rules/` | The dominoes rules. No database code, so they're easy to test. |
| `api/repo/` | All the SQL. Every query is a prepared statement. |
| `api/templates/` | The HTML pages. |
| `chat/` | The Node WebSocket service. |
| `public/` | CSS, JavaScript and images for the browser. |
| `db/` | The schema, the 28 tiles, and the database user. |

Every file has a comment at the top saying what it does.

## Security

- **Registration token:** an HMAC-SHA256 of a random nonce, your IP, your browser and a timestamp. It's stored in the database, expires after 15 minutes, can only be used once, and has to come back from the same IP and browser it was issued to.
- **Passwords:** hashed with bcrypt (cost 12). Login is rate-limited, and a wrong username gives the same error as a wrong password.
- **Sessions:** 32 random bytes in an HttpOnly, Secure, SameSite cookie. Only a SHA-256 hash of the session ID is stored. Sessions expire after 2 hours of inactivity.
- **CSRF:** every request that changes something needs a CSRF token in a header and has to come from this site.
- **WebSockets:** the Origin and the session are checked before the connection is accepted. Each game has its own chat room, and only its two players can join it.
- **XSS:** user text is always shown with `textContent`, never `innerHTML`.
- **Game moves:** every move is checked on the server and saved in one transaction with the game row locked. A version number rejects moves made on an out-of-date board.
- **Database user:** the app's MySQL user can only select, insert, update and delete. It can't drop tables or create users.
