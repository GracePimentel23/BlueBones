// chat/src/config.js
//
// Reads the same .env as Go.

// settings for the socket service, uses the same .env as the go api
import { existsSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
const envFile = path.join(root, '.env');
if (existsSync(envFile)) {
  process.loadEnvFile(envFile); // won't override vars that are already set
}

// env returns the env var, or def if it is missing or empty
const env = (key, def) => (process.env[key] && process.env[key] !== '' ? process.env[key] : def);

const config = {
  host: env('CHAT_HOST', '127.0.0.1'), // internal only, browsers go through the go proxy
  port: Number(env('CHAT_PORT', '8081')),
  internalSecret: env('INTERNAL_SECRET', ''),
  allowedOrigins: env('ALLOWED_ORIGINS', 'http://localhost:8080,http://127.0.0.1:8080')
    .split(',').map((s) => s.trim()).filter(Boolean),
  db: {
    host: env('DB_HOST', '127.0.0.1'),
    port: Number(env('DB_PORT', '3306')),
    user: env('DB_USER', 'dominoes_app'),
    password: env('DB_PASSWORD', ''),
    database: env('DB_NAME', 'dominoes'),
  },
  maxMessageLength: 500,
  chatIntervalMs: 1000,      // 1 msg per second per user
  offlineGraceMs: 4000,      // switching pages reconnects fast, so don't flicker offline
  heartbeatMs: 30000,
  maxFrameBytes: 4096,
};

if (config.internalSecret.length < 16) {
  console.error('INTERNAL_SECRET must be set (16+ chars); copy .env.example to .env');
  process.exit(1);
}

export default config;
