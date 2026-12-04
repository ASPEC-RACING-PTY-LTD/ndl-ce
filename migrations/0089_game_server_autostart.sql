-- Game servers start again by themselves when the host or the control plane
-- comes back, unless autostart is turned off. New servers have it on.
-- Servers that are switched off when this lands get it off, so a reboot
-- does not bring back something that was stopped on purpose.
ALTER TABLE game_servers ADD COLUMN IF NOT EXISTS autostart boolean NOT NULL DEFAULT true;

UPDATE game_servers SET autostart = false WHERE desired_power <> 'running';
