-- The built-in system bot (BotFather, id 1) and the owner (id 100, the person the host token stands for).
-- BotFather has no usable token: its hash is a fixed non-hash value, and system bots never pass Bot API auth.
INSERT INTO msg_users (id, username, first_name, is_bot, created_at) VALUES
    (1, 'BotFather', 'BotFather', 1, '2026-12-12T00:00:00.000000Z'),
    (100, 'owner', 'Owner', 0, '2026-12-12T00:00:00.000000Z');
INSERT INTO msg_bots (user_id, owner_id, token_hash, description, about, commands, system, created_at) VALUES
    (1, 100, 'system', 'BotFather is the one bot to rule them all. Use it to create new bots and manage your existing bots.',
     'Create and manage bots', '[{"command":"newbot","description":"create a new bot"},{"command":"mybots","description":"edit your bots"},{"command":"token","description":"generate a new token"},{"command":"setname","description":"change a bot''s name"},{"command":"setdescription","description":"change bot description"},{"command":"setabouttext","description":"change bot about info"},{"command":"setcommands","description":"change the list of commands"},{"command":"deletebot","description":"delete a bot"},{"command":"cancel","description":"cancel the current operation"}]',
     1, '2026-12-12T00:00:00.000000Z');
