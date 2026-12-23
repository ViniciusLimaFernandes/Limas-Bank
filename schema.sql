PRAGMA journal_mode=WAL;
PRAGMA foreign_keys=ON;
PRAGMA busy_timeout=5000;
BEGIN;
CREATE TABLE IF NOT EXISTS config (
 id INTEGER PRIMARY KEY CHECK(id=1),
 capacity INTEGER NOT NULL CHECK(capacity BETWEEN 2 AND 12),
 version INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS users (
 id INTEGER PRIMARY KEY,
 login TEXT UNIQUE NOT NULL COLLATE NOCASE,
 name TEXT NOT NULL,
 hash BLOB NOT NULL,
 joined INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS sessions (
 token BLOB PRIMARY KEY,
 uid INTEGER NOT NULL REFERENCES users,
 expires INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS rounds (
 id INTEGER PRIMARY KEY,
 kind TEXT NOT NULL CHECK(kind IN ('Premium','Normal')),
 num INTEGER NOT NULL,
 status TEXT NOT NULL DEFAULT 'open' CHECK(status IN ('open','sold','cancelled')),
 winner INTEGER REFERENCES users,
 price INTEGER,
 direct INTEGER NOT NULL DEFAULT 0,
 closed TEXT,
 CHECK((status='sold' AND winner>1 AND winner IS NOT NULL AND price BETWEEN 5 AND 100 AND price IS NOT NULL)
    OR (status!='sold' AND winner IS NULL AND price IS NULL)),
 UNIQUE(kind,winner)
);
CREATE UNIQUE INDEX IF NOT EXISTS active ON rounds(status) WHERE status='open';
CREATE UNIQUE INDEX IF NOT EXISTS gift ON rounds(kind,num) WHERE status!='cancelled';
CREATE TABLE IF NOT EXISTS bids (
 seq INTEGER PRIMARY KEY,
 round INTEGER NOT NULL REFERENCES rounds,
 uid INTEGER NOT NULL REFERENCES users,
 amount INTEGER NOT NULL CHECK(amount BETWEEN 5 AND 100),
 received TEXT NOT NULL,
 UNIQUE(round,amount)
);
CREATE TABLE IF NOT EXISTS commands (
 uid INTEGER NOT NULL REFERENCES users,
 key TEXT NOT NULL,
 fingerprint BLOB NOT NULL,
 PRIMARY KEY(uid,key)
);
-- The sold round IS the debit. There is no second balance to reconcile.
CREATE VIEW IF NOT EXISTS accounts AS
 SELECT u.id,u.login,u.name,u.joined,100-COALESCE(SUM(r.price),0) AS balance
 FROM users u LEFT JOIN rounds r ON u.id=r.winner WHERE u.id>1 GROUP BY u.id;
CREATE TRIGGER IF NOT EXISTS solvent BEFORE UPDATE OF winner ON rounds
 WHEN NEW.price > (SELECT balance FROM accounts WHERE id=NEW.winner)
 BEGIN SELECT RAISE(ABORT,'insufficient funds'); END;
PRAGMA user_version=1;
COMMIT;
