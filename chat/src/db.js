// chat/src/db.js
//
// Session lookup, online status, checking that a user is a player in a game,
// and saving messages. Every query uses pool.execute, a real prepared
// statement.

// db stuff for the socket service. every query uses pool.execute() so it's
// a real prepared statement with bound params
import mysql from 'mysql2/promise';
import config from './config.js';

const pool = mysql.createPool({
  ...config.db,
  connectionLimit: 10,
  timezone: 'Z',
  dateStrings: false,
  charset: 'utf8mb4_unicode_ci',
});

// keep every connection in UTC like the go side
pool.pool.on('connection', (conn) => {
  conn.query("SET time_zone = '+00:00'");
});

// sessionUser gets { id, username } for a session hash, or null if there's no
// such session or it expired
export async function sessionUser(sessionHash) {
  const [rows] = await pool.execute(
    `SELECT u.user_id AS id, u.username
       FROM sessions s JOIN users u ON u.user_id = s.user_id
      WHERE s.session_id = ? AND s.expires_at > UTC_TIMESTAMP()`,
    [sessionHash],
  );
  return rows[0] || null;
}

// setOnline marks a user online or offline and updates when they were last seen
export async function setOnline(userId, online) {
  await pool.execute(
    'UPDATE users SET is_online = ?, last_seen_at = UTC_TIMESTAMP() WHERE user_id = ?',
    [online ? 1 : 0, userId],
  );
}

// resetPresence marks everyone offline, used once at startup
export async function resetPresence() {
  await pool.execute('UPDATE users SET is_online = FALSE WHERE is_online = TRUE');
}

// onlinePlayers is the lobby list: everyone online, available or in_game
export async function onlinePlayers() {
  const [rows] = await pool.execute(
    `SELECT u.user_id AS id, u.username,
            EXISTS (SELECT 1 FROM games g
                     WHERE g.status = 'active'
                       AND (g.player1_id = u.user_id OR g.player2_id = u.user_id)) AS inGame
       FROM users u
      WHERE u.is_online = TRUE
      ORDER BY u.username`,
  );
  return rows.map((r) => ({ id: r.id, username: r.username, status: r.inGame ? 'in_game' : 'available' }));
}

// isGamePlayer is true if the user is one of the 2 players in that game.
// used before letting a socket into a game room
export async function isGamePlayer(gameId, userId) {
  const [rows] = await pool.execute(
    'SELECT 1 FROM games WHERE game_id = ? AND (player1_id = ? OR player2_id = ?)',
    [gameId, userId, userId],
  );
  return rows.length > 0;
}

// saveMessage stores a chat message and returns its id and time. the body is
// saved as plain text, escaping happens when it's shown
export async function saveMessage(roomType, gameId, userId, body) {
  const [res] = await pool.execute(
    'INSERT INTO chat_messages (room_type, game_id, user_id, body, created_at) VALUES (?, ?, ?, ?, UTC_TIMESTAMP(3))',
    [roomType, gameId, userId, body],
  );
  const [rows] = await pool.execute(
    'SELECT message_id AS id, created_at AS sentAt FROM chat_messages WHERE message_id = ?',
    [res.insertId],
  );
  return rows[0];
}

export default pool;
