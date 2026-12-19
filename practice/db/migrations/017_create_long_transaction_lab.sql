CREATE TABLE IF NOT EXISTS long_transaction_lab_guard (
    id INTEGER PRIMARY KEY
);

INSERT INTO long_transaction_lab_guard (id)
VALUES (1)
ON CONFLICT (id) DO NOTHING;
