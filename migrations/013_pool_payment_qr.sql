-- The collector's payment QR (an image address), shown to members paying into
-- the pool. Only the collector sets it; it's cleared when the collector changes.
ALTER TABLE trip_pools ADD COLUMN payment_qr text;

---- create above / drop below ----

ALTER TABLE trip_pools DROP COLUMN payment_qr;
