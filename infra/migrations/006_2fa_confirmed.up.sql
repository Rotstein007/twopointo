-- Add recovery_confirmed_at to track whether the user has acknowledged their
-- recovery codes. NULL = not yet confirmed (first-setup flow not complete).
-- Non-NULL = confirmed; the setup screen and recovery codes are never shown again.
ALTER TABLE two_fa ADD COLUMN recovery_confirmed_at TIMESTAMPTZ;
