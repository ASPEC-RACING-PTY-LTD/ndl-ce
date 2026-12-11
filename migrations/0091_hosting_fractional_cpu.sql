-- Managed servers can be sold a fraction of a CPU (0.5 is half of one
-- core's time). Whole numbers stored before stay as they were.
ALTER TABLE hosting_servers ALTER COLUMN vcpu TYPE numeric(8, 2) USING vcpu::numeric(8, 2);
