-- db/app_user.sql
--
-- Creates dominoes_app with only SELECT, INSERT, UPDATE, DELETE. It can't
-- drop tables or create users.

-- db user for the app, it only gets the permissions it needs
-- change the password first and put the same one in .env (DB_PASSWORD)
-- run as root:  mysql -u root -p < db/app_user.sql

CREATE USER IF NOT EXISTS 'dominoes_app'@'localhost' IDENTIFIED BY 'change-me-please';
GRANT SELECT, INSERT, UPDATE, DELETE ON dominoes.* TO 'dominoes_app'@'localhost';
FLUSH PRIVILEGES;
