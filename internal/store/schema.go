package store

import "github.com/zekihan/go-commons/oidcauth"

// Migrations are applied in order; PRAGMA user_version records how many ran.
var Migrations = []string{
	`
	CREATE TABLE payment_methods (
		id TEXT PRIMARY KEY NOT NULL,
		name TEXT NOT NULL,
		last_digits TEXT,
		expires TEXT
	);

	CREATE TABLE subscriptions (
		id TEXT PRIMARY KEY NOT NULL,
		name TEXT NOT NULL,
		statement_names TEXT NOT NULL,
		tags TEXT NOT NULL,
		members TEXT NOT NULL,
		seats INTEGER,
		paid_with TEXT REFERENCES payment_methods(id) DEFERRABLE INITIALLY DEFERRED,
		account TEXT NOT NULL,
		end_dates TEXT NOT NULL,
		notice_days INTEGER,
		notes TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);

	CREATE TABLE prices (
		id TEXT PRIMARY KEY NOT NULL,
		subscription_id TEXT NOT NULL REFERENCES subscriptions(id) DEFERRABLE INITIALLY DEFERRED,
		first_charge_on TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('fixed', 'variable')),
		amount INTEGER CHECK (amount >= 0),
		currency TEXT NOT NULL,
		interval_unit TEXT NOT NULL CHECK (interval_unit IN ('day', 'week', 'month', 'year')),
		interval_count INTEGER NOT NULL CHECK (interval_count > 0),
		billing_day INTEGER CHECK (billing_day BETWEEN 1 AND 31),
		starts_period INTEGER NOT NULL,
		CHECK (kind = 'variable' OR amount IS NOT NULL),
		UNIQUE (subscription_id, first_charge_on)
	);

	CREATE TABLE charges (
		id TEXT PRIMARY KEY NOT NULL,
		subscription_id TEXT NOT NULL REFERENCES subscriptions(id) DEFERRABLE INITIALLY DEFERRED,
		source TEXT NOT NULL CHECK (source IN ('receipt', 'statement')),
		kind TEXT NOT NULL CHECK (kind IN ('regular', 'extra', 'refund')),
		date TEXT NOT NULL,
		amount INTEGER NOT NULL CHECK (amount >= 0),
		currency TEXT NOT NULL,
		original_amount INTEGER CHECK (original_amount >= 0),
		original_currency TEXT,
		billing_date TEXT,
		decision TEXT,
		keep_price INTEGER NOT NULL,
		recorded_at INTEGER NOT NULL,
		removed_at INTEGER,
		note TEXT NOT NULL,
		CHECK (source = 'receipt' OR currency = 'TRY'),
		CHECK ((original_amount IS NULL) = (original_currency IS NULL))
	);
	CREATE INDEX idx_charges_subscription ON charges(subscription_id, recorded_at);

	-- Times are microseconds and always increase, so that what was recorded
	-- after a removal can be told from what was there before.
	CREATE TABLE changes (
		seq INTEGER PRIMARY KEY AUTOINCREMENT,
		id TEXT NOT NULL UNIQUE,
		actor TEXT NOT NULL,
		op TEXT NOT NULL,
		text TEXT NOT NULL,
		subscription_ids TEXT NOT NULL,
		undoes TEXT,
		body TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX idx_changes_created ON changes(created_at);
	CREATE INDEX idx_changes_undoes ON changes(undoes);

	CREATE TABLE applied_ops (
		op_id TEXT PRIMARY KEY NOT NULL,
		request TEXT NOT NULL,
		result TEXT NOT NULL,
		created_at INTEGER NOT NULL
	);
	CREATE INDEX idx_applied_ops_created ON applied_ops(created_at);

	-- TRY per whole unit, as the source wrote it. A stored rate never changes.
	CREATE TABLE exchange_rates (
		currency TEXT NOT NULL,
		date TEXT NOT NULL,
		rate TEXT NOT NULL,
		PRIMARY KEY (currency, date)
	) WITHOUT ROWID;

	-- The days that were asked for, whether or not each had a rate.
	CREATE TABLE exchange_rate_ranges (
		currency TEXT PRIMARY KEY NOT NULL,
		first_on TEXT NOT NULL,
		last_on TEXT NOT NULL
	) WITHOUT ROWID;
	` + oidcauth.Migration,
	`ALTER TABLE changes ADD COLUMN request TEXT NOT NULL DEFAULT '';`,
	`ALTER TABLE charges ADD COLUMN version_of TEXT;`,
	// Which days are known follows from the rates.
	`DROP TABLE exchange_rate_ranges;`,
}
