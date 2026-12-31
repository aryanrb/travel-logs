-- A receiver can say a payment never arrived: it stays, marked disputed, and doesn't count
-- until they confirm it after all or the payer asks again.
ALTER TABLE settlements DROP CONSTRAINT settlements_status_check;
ALTER TABLE settlements ADD CONSTRAINT settlements_status_check CHECK (status IN ('completed', 'pending', 'disputed'));

---- create above / drop below ----

UPDATE settlements SET status = 'pending' WHERE status = 'disputed';
ALTER TABLE settlements DROP CONSTRAINT settlements_status_check;
ALTER TABLE settlements ADD CONSTRAINT settlements_status_check CHECK (status IN ('completed', 'pending'));
