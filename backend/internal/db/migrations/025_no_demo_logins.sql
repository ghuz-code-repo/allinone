-- The start page no longer lists the demo accounts: their passwords must not stay in the database in plain text.
DELETE FROM settings WHERE key = 'demo_logins';
