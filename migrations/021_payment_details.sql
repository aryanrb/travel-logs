-- How someone likes to be paid back: a payment QR image (eSewa, Khalti, Fonepay, bank) and a short note.
-- Shown only to people on a trip with them.
ALTER TABLE users
    ADD COLUMN payment_qr text,
    ADD COLUMN payment_note text CHECK (char_length(payment_note) <= 120);

---- create above / drop below ----

ALTER TABLE users DROP COLUMN payment_note, DROP COLUMN payment_qr;
