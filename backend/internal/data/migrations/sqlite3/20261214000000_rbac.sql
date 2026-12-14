-- +goose Up
-- Role-based access control. Roles are instance-wide permission sets used as
-- global roles (user_roles), as membership roles inside a collection
-- (user_groups.role_id) and as collection grants (group_role_grants). The
-- built-in roles use fixed IDs (see internal/core/permissions). Existing data
-- is backfilled so nobody loses access they had before.

CREATE TABLE IF NOT EXISTS roles
(
    id          uuid     NOT NULL PRIMARY KEY,
    created_at  datetime NOT NULL,
    updated_at  datetime NOT NULL,
    key         text,
    name        text     NOT NULL,
    description text,
    permissions json     NOT NULL,
    is_system   bool     NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX IF NOT EXISTS roles_key_key ON roles (key);
CREATE UNIQUE INDEX IF NOT EXISTS roles_name_key ON roles (name);

CREATE TABLE IF NOT EXISTS user_roles
(
    user_id uuid NOT NULL
        CONSTRAINT user_roles_user_id REFERENCES users ON DELETE CASCADE,
    role_id uuid NOT NULL
        CONSTRAINT user_roles_role_id REFERENCES roles ON DELETE CASCADE,
    PRIMARY KEY (user_id, role_id)
);

CREATE TABLE IF NOT EXISTS group_role_grants
(
    id         uuid     NOT NULL PRIMARY KEY,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    group_id   uuid     NOT NULL
        CONSTRAINT group_role_grants_groups_role_grants REFERENCES groups ON DELETE CASCADE,
    role_id    uuid     NOT NULL
        CONSTRAINT group_role_grants_roles_group_grants REFERENCES roles ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS grouprolegrant_group_id_role_id ON group_role_grants (group_id, role_id);

ALTER TABLE users ADD COLUMN disabled bool NOT NULL DEFAULT false;
-- No REFERENCES on the two role_id columns: SQLite cannot drop a column that
-- is part of a foreign key, which the down migration needs. The repository
-- clears them when a role is deleted.
ALTER TABLE user_groups ADD COLUMN role_id uuid;
ALTER TABLE group_invitation_tokens ADD COLUMN role_id uuid;

INSERT INTO roles (id, created_at, updated_at, key, name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000001', strftime('%Y-%m-%d %H:%M:%f', 'now'), strftime('%Y-%m-%d %H:%M:%f', 'now'), 'admin', 'Administrator', 'Full access to the instance, all users and all collections.', '["users.view", "users.manage", "roles.manage", "collections.create", "collections.manage_all", "collection.view", "collection.edit", "collection.delete", "collection.members", "items.view", "items.create", "items.edit", "items.move", "items.delete", "labels.create", "labels.print", "data.import", "data.export"]', true)
ON CONFLICT DO NOTHING;
INSERT INTO roles (id, created_at, updated_at, key, name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000002', strftime('%Y-%m-%d %H:%M:%f', 'now'), strftime('%Y-%m-%d %H:%M:%f', 'now'), 'manager', 'Manager', 'Creates collections and fully manages the collections they belong to.', '["users.view", "collections.create", "collection.view", "collection.edit", "collection.delete", "collection.members", "items.view", "items.create", "items.edit", "items.move", "items.delete", "labels.create", "labels.print", "data.import", "data.export"]', true)
ON CONFLICT DO NOTHING;
INSERT INTO roles (id, created_at, updated_at, key, name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000003', strftime('%Y-%m-%d %H:%M:%f', 'now'), strftime('%Y-%m-%d %H:%M:%f', 'now'), 'user', 'User', 'Works with the inventory of the collections they belong to.', '["collection.view", "items.view", "items.create", "items.edit", "items.move", "items.delete", "labels.create", "labels.print", "data.export"]', true)
ON CONFLICT DO NOTHING;
INSERT INTO roles (id, created_at, updated_at, key, name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000004', strftime('%Y-%m-%d %H:%M:%f', 'now'), strftime('%Y-%m-%d %H:%M:%f', 'now'), 'viewer', 'Viewer', 'Read-only access to the collections they belong to.', '["collection.view", "items.view", "labels.print"]', true)
ON CONFLICT DO NOTHING;

-- Administrators: explicit superusers, otherwise the oldest account.
INSERT INTO user_roles (user_id, role_id)
SELECT id, '3f1b6a2e-7c41-4d6a-9a51-000000000001' FROM users WHERE is_superuser = true OR superuser = true
ON CONFLICT DO NOTHING;

INSERT INTO user_roles (user_id, role_id)
SELECT id, '3f1b6a2e-7c41-4d6a-9a51-000000000001' FROM users
WHERE NOT EXISTS (SELECT 1 FROM user_roles WHERE role_id = '3f1b6a2e-7c41-4d6a-9a51-000000000001')
ORDER BY created_at ASC
LIMIT 1
ON CONFLICT DO NOTHING;

-- Owners of a collection keep the right to create collections: Manager.
INSERT INTO user_roles (user_id, role_id)
SELECT DISTINCT ug.user_id, '3f1b6a2e-7c41-4d6a-9a51-000000000002' FROM user_groups ug
WHERE ug.role = 'owner'
  AND NOT EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = ug.user_id)
ON CONFLICT DO NOTHING;

-- Everybody else: User.
INSERT INTO user_roles (user_id, role_id)
SELECT id, '3f1b6a2e-7c41-4d6a-9a51-000000000003' FROM users
WHERE NOT EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = users.id)
ON CONFLICT DO NOTHING;

-- Membership roles mirror the legacy owner flag.
UPDATE user_groups SET role_id = '3f1b6a2e-7c41-4d6a-9a51-000000000002' WHERE role = 'owner' AND role_id IS NULL;
UPDATE user_groups SET role_id = '3f1b6a2e-7c41-4d6a-9a51-000000000003' WHERE role_id IS NULL;

-- +goose Down
ALTER TABLE group_invitation_tokens DROP COLUMN role_id;
ALTER TABLE user_groups DROP COLUMN role_id;
ALTER TABLE users DROP COLUMN disabled;
DROP TABLE IF EXISTS group_role_grants;
DROP TABLE IF EXISTS user_roles;
DROP TABLE IF EXISTS roles;
