-- db/schema.sql
--
-- Creates the 10 tables matching the ER diagram, with keys and constraints.
-- Accounts: users, registration_tokens, sessions. Game: tiles, games,
-- challenges, game_tiles, moves. Other: chat_messages, player_stats. Drops
-- the old tables first, so it can be re-run.

-- bluebones db schema
-- 10 tables, same as the ER diagram from my proposal
-- run as root:  mysql -u root -p < db/schema.sql

CREATE DATABASE IF NOT EXISTS dominoes
  CHARACTER SET utf8mb4
  COLLATE utf8mb4_unicode_ci;

USE dominoes;

-- drop in reverse order so this can be rerun
DROP TABLE IF EXISTS player_stats;
DROP TABLE IF EXISTS chat_messages;
DROP TABLE IF EXISTS moves;
DROP TABLE IF EXISTS game_tiles;
DROP TABLE IF EXISTS challenges;
DROP TABLE IF EXISTS games;
DROP TABLE IF EXISTS tiles;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS registration_tokens;
DROP TABLE IF EXISTS users;

-- one row per player
CREATE TABLE users (
  user_id       INT UNSIGNED NOT NULL AUTO_INCREMENT,
  username      VARCHAR(20)  NOT NULL,
  password_hash CHAR(60)     NOT NULL,              -- bcrypt hash, never the plain password
  is_online     BOOLEAN      NOT NULL DEFAULT FALSE, -- node updates this
  created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_seen_at  DATETIME     NULL,
  PRIMARY KEY (user_id),
  UNIQUE KEY uq_users_username (username),
  KEY ix_users_online (is_online)
) ENGINE=InnoDB;

-- one time nonces for the register page
CREATE TABLE registration_tokens (
  token_id   INT UNSIGNED NOT NULL AUTO_INCREMENT,
  token      CHAR(64)     NOT NULL,  -- HMAC-SHA256(nonce|ip|ua|timestamp), hex
  ip_address VARCHAR(45)  NOT NULL,
  user_agent VARCHAR(255) NOT NULL,
  created_at DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at DATETIME     NOT NULL,  -- created_at + 15 minutes
  used_at    DATETIME     NULL,      -- set once used so it can't be replayed
  PRIMARY KEY (token_id),
  UNIQUE KEY uq_regtok_token (token),
  KEY ix_regtok_expires (expires_at)
) ENGINE=InnoDB;

-- server side sessions. session_id is the sha-256 of the cookie so if the
-- db ever leaked nobody could use it as a real cookie
CREATE TABLE sessions (
  session_id CHAR(64)     NOT NULL,
  user_id    INT UNSIGNED NOT NULL,
  csrf_token CHAR(64)     NOT NULL,
  ip_address VARCHAR(45)  NOT NULL,
  user_agent VARCHAR(255) NOT NULL,
  created_at DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at DATETIME     NOT NULL,  -- sliding, 2 hrs after the last request
  PRIMARY KEY (session_id),
  KEY ix_sessions_user (user_id),
  KEY ix_sessions_expires (expires_at),
  CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users (user_id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- the 28 double-six tiles, seed.sql fills this
CREATE TABLE tiles (
  tile_id TINYINT UNSIGNED NOT NULL,
  pip_a   TINYINT UNSIGNED NOT NULL,  -- lower half
  pip_b   TINYINT UNSIGNED NOT NULL,  -- higher half
  PRIMARY KEY (tile_id),
  UNIQUE KEY uq_tiles_pips (pip_a, pip_b),
  CONSTRAINT ck_tiles_a CHECK (pip_a BETWEEN 0 AND 6),
  CONSTRAINT ck_tiles_b CHECK (pip_b BETWEEN 0 AND 6),
  CONSTRAINT ck_tiles_order CHECK (pip_a <= pip_b)
) ENGINE=InnoDB;

CREATE TABLE games (
  game_id            INT UNSIGNED      NOT NULL AUTO_INCREMENT,
  player1_id         INT UNSIGNED      NOT NULL,  -- challenger
  player2_id         INT UNSIGNED      NOT NULL,  -- opponent
  current_turn_id    INT UNSIGNED      NULL,      -- NULL once the game ends
  status             ENUM('active','finished') NOT NULL DEFAULT 'active',
  left_end           TINYINT UNSIGNED  NULL,
  right_end          TINYINT UNSIGNED  NULL,
  consecutive_passes TINYINT UNSIGNED  NOT NULL DEFAULT 0,
  version            INT UNSIGNED      NOT NULL DEFAULT 0,  -- for optimistic locking
  winner_id          INT UNSIGNED      NULL,
  end_reason         ENUM('domino','blocked','forfeit') NULL,
  winner_points      SMALLINT UNSIGNED NOT NULL DEFAULT 0,
  created_at         DATETIME          NOT NULL DEFAULT CURRENT_TIMESTAMP,
  ended_at           DATETIME          NULL,
  PRIMARY KEY (game_id),
  KEY ix_games_p1_status (player1_id, status),
  KEY ix_games_p2_status (player2_id, status),
  CONSTRAINT fk_games_p1     FOREIGN KEY (player1_id)      REFERENCES users (user_id),
  CONSTRAINT fk_games_p2     FOREIGN KEY (player2_id)      REFERENCES users (user_id),
  CONSTRAINT fk_games_turn   FOREIGN KEY (current_turn_id) REFERENCES users (user_id),
  CONSTRAINT fk_games_winner FOREIGN KEY (winner_id)       REFERENCES users (user_id)
) ENGINE=InnoDB;

CREATE TABLE challenges (
  challenge_id  INT UNSIGNED NOT NULL AUTO_INCREMENT,
  challenger_id INT UNSIGNED NOT NULL,
  opponent_id   INT UNSIGNED NOT NULL,
  status        ENUM('pending','accepted','declined','expired','cancelled') NOT NULL DEFAULT 'pending',
  game_id       INT UNSIGNED NULL,
  created_at    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expires_at    DATETIME     NOT NULL,  -- created_at + 60 seconds
  PRIMARY KEY (challenge_id),
  KEY ix_chal_status_exp (status, expires_at),
  KEY ix_chal_challenger (challenger_id, status),
  KEY ix_chal_opponent (opponent_id, status),
  CONSTRAINT fk_chal_challenger FOREIGN KEY (challenger_id) REFERENCES users (user_id),
  CONSTRAINT fk_chal_opponent   FOREIGN KEY (opponent_id)   REFERENCES users (user_id),
  CONSTRAINT fk_chal_game       FOREIGN KEY (game_id)       REFERENCES games (game_id)
) ENGINE=InnoDB;

-- where every tile is in each game
CREATE TABLE game_tiles (
  game_id        INT UNSIGNED     NOT NULL,
  tile_id        TINYINT UNSIGNED NOT NULL,
  location       ENUM('boneyard','hand','board') NOT NULL DEFAULT 'boneyard',
  owner_id       INT UNSIGNED     NULL,  -- set only while location = 'hand'
  boneyard_order TINYINT UNSIGNED NULL,  -- shuffled draw order
  board_seq      TINYINT UNSIGNED NULL,  -- order placed on the board
  board_side     ENUM('left','right','center') NULL,
  flipped        BOOLEAN          NOT NULL DEFAULT FALSE,  -- pip_b faces the left end
  PRIMARY KEY (game_id, tile_id),
  KEY ix_gt_location (game_id, location),
  CONSTRAINT fk_gt_game  FOREIGN KEY (game_id)  REFERENCES games (game_id) ON DELETE CASCADE,
  CONSTRAINT fk_gt_tile  FOREIGN KEY (tile_id)  REFERENCES tiles (tile_id),
  CONSTRAINT fk_gt_owner FOREIGN KEY (owner_id) REFERENCES users (user_id)
) ENGINE=InnoDB;

-- log of every move in a game (only ever inserted into)
CREATE TABLE moves (
  move_id     BIGINT UNSIGNED   NOT NULL AUTO_INCREMENT,
  game_id     INT UNSIGNED      NOT NULL,
  user_id     INT UNSIGNED      NOT NULL,
  move_number SMALLINT UNSIGNED NOT NULL,
  action      ENUM('play','draw','pass','forfeit') NOT NULL,
  tile_id     TINYINT UNSIGNED  NULL,
  side        ENUM('left','right','center') NULL,
  created_at  DATETIME          NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (move_id),
  UNIQUE KEY uq_moves_game_num (game_id, move_number),
  CONSTRAINT fk_moves_game FOREIGN KEY (game_id) REFERENCES games (game_id) ON DELETE CASCADE,
  CONSTRAINT fk_moves_user FOREIGN KEY (user_id) REFERENCES users (user_id),
  CONSTRAINT fk_moves_tile FOREIGN KEY (tile_id) REFERENCES tiles (tile_id)
) ENGINE=InnoDB;

CREATE TABLE chat_messages (
  message_id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  room_type  ENUM('lobby','game') NOT NULL,
  game_id    INT UNSIGNED    NULL,
  user_id    INT UNSIGNED    NOT NULL,
  body       VARCHAR(500)    NOT NULL,  -- stored raw, escaped on display
  created_at DATETIME(3)     NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  PRIMARY KEY (message_id),
  KEY ix_chat_room (room_type, game_id, created_at),
  CONSTRAINT fk_chat_game FOREIGN KEY (game_id) REFERENCES games (game_id) ON DELETE CASCADE,
  CONSTRAINT fk_chat_user FOREIGN KEY (user_id) REFERENCES users (user_id)
) ENGINE=InnoDB;

-- running totals, updated in the same transaction that ends the game
CREATE TABLE player_stats (
  user_id        INT UNSIGNED      NOT NULL,
  games_played   INT UNSIGNED      NOT NULL DEFAULT 0,
  wins           INT UNSIGNED      NOT NULL DEFAULT 0,
  losses         INT UNSIGNED      NOT NULL DEFAULT 0,
  draws          INT UNSIGNED      NOT NULL DEFAULT 0,
  total_points   INT UNSIGNED      NOT NULL DEFAULT 0,
  current_streak SMALLINT UNSIGNED NOT NULL DEFAULT 0,
  best_streak    SMALLINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (user_id),
  CONSTRAINT fk_stats_user FOREIGN KEY (user_id) REFERENCES users (user_id) ON DELETE CASCADE
) ENGINE=InnoDB;
