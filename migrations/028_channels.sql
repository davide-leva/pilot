-- +goose Up
ALTER TABLE monitor_events ADD COLUMN channel text NOT NULL DEFAULT 'Pannello' CHECK(channel IN ('Pannello','Telegram','Webhook','Gotify'));
UPDATE monitor_events SET channel='Telegram' WHERE delivery!='panel';
-- +goose Down
ALTER TABLE monitor_events DROP COLUMN channel;
