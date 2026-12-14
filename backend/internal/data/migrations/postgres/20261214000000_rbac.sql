-- +goose Up
-- Role-based access control. Roles are instance-wide permission sets used as
-- global roles (user_roles), as membership roles inside a collection
-- (user_groups.role_id) and as collection grants (group_role_grants). The
-- built-in roles use fixed IDs (see internal/core/permissions). Existing data
-- is backfilled so nobody loses access they had before.

CREATE TABLE IF NOT EXISTS "roles"
(
    "id"          uuid                   NOT NULL,
    "created_at"  timestamptz            NOT NULL,
    "updated_at"  timestamptz            NOT NULL,
    "key"         character varying(50)  NULL,
    "name"        character varying(100) NOT NULL,
    "description" character varying(1000) NULL,
    "permissions" jsonb                  NOT NULL,
    "is_system"   boolean                NOT NULL DEFAULT false,
    PRIMARY KEY ("id")
);
CREATE UNIQUE INDEX IF NOT EXISTS "roles_key_key" ON "roles" ("key");
CREATE UNIQUE INDEX IF NOT EXISTS "roles_name_key" ON "roles" ("name");

CREATE TABLE IF NOT EXISTS "user_roles"
(
    "user_id" uuid NOT NULL,
    "role_id" uuid NOT NULL,
    PRIMARY KEY ("user_id", "role_id"),
    CONSTRAINT "user_roles_user_id" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON DELETE CASCADE,
    CONSTRAINT "user_roles_role_id" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS "group_role_grants"
(
    "id"         uuid        NOT NULL,
    "created_at" timestamptz NOT NULL,
    "updated_at" timestamptz NOT NULL,
    "group_id"   uuid        NOT NULL,
    "role_id"    uuid        NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "group_role_grants_groups_role_grants" FOREIGN KEY ("group_id") REFERENCES "groups" ("id") ON DELETE CASCADE,
    CONSTRAINT "group_role_grants_roles_group_grants" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS "grouprolegrant_group_id_role_id" ON "group_role_grants" ("group_id", "role_id");

ALTER TABLE "users" ADD COLUMN "disabled" boolean NOT NULL DEFAULT false;
ALTER TABLE "user_groups" ADD COLUMN "role_id" uuid NULL
    CONSTRAINT "user_groups_roles_role_id" REFERENCES "roles" ("id") ON DELETE SET NULL;
ALTER TABLE "group_invitation_tokens" ADD COLUMN "role_id" uuid NULL
    CONSTRAINT "group_invitation_tokens_roles_invitations" REFERENCES "roles" ("id") ON DELETE SET NULL;

INSERT INTO roles (id, created_at, updated_at, "key", name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000001'::uuid, now(), now(), 'admin', 'Administrator', 'Full access to the instance, all users and all collections.', '["users.view", "users.manage", "roles.manage", "collections.create", "collections.manage_all", "collection.view", "collection.edit", "collection.delete", "collection.members", "items.view", "items.create", "items.edit", "items.move", "items.delete", "labels.create", "labels.print", "data.import", "data.export"]'::jsonb, true)
ON CONFLICT DO NOTHING;
INSERT INTO roles (id, created_at, updated_at, "key", name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000002'::uuid, now(), now(), 'manager', 'Manager', 'Creates collections and fully manages the collections they belong to.', '["users.view", "collections.create", "collection.view", "collection.edit", "collection.delete", "collection.members", "items.view", "items.create", "items.edit", "items.move", "items.delete", "labels.create", "labels.print", "data.import", "data.export"]'::jsonb, true)
ON CONFLICT DO NOTHING;
INSERT INTO roles (id, created_at, updated_at, "key", name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000003'::uuid, now(), now(), 'user', 'User', 'Works with the inventory of the collections they belong to.', '["collection.view", "items.view", "items.create", "items.edit", "items.move", "items.delete", "labels.create", "labels.print", "data.export"]'::jsonb, true)
ON CONFLICT DO NOTHING;
INSERT INTO roles (id, created_at, updated_at, "key", name, description, permissions, is_system)
VALUES ('3f1b6a2e-7c41-4d6a-9a51-000000000004'::uuid, now(), now(), 'viewer', 'Viewer', 'Read-only access to the collections they belong to.', '["collection.view", "items.view", "labels.print"]'::jsonb, true)
ON CONFLICT DO NOTHING;

-- Administrators: explicit superusers, otherwise the oldest account.
INSERT INTO user_roles (user_id, role_id)
SELECT id, '3f1b6a2e-7c41-4d6a-9a51-000000000001'::uuid FROM users WHERE is_superuser = true OR superuser = true
ON CONFLICT DO NOTHING;

INSERT INTO user_roles (user_id, role_id)
SELECT id, '3f1b6a2e-7c41-4d6a-9a51-000000000001'::uuid FROM users
WHERE NOT EXISTS (SELECT 1 FROM user_roles WHERE role_id = '3f1b6a2e-7c41-4d6a-9a51-000000000001'::uuid)
ORDER BY created_at ASC
LIMIT 1
ON CONFLICT DO NOTHING;

-- Owners of a collection keep the right to create collections: Manager.
INSERT INTO user_roles (user_id, role_id)
SELECT DISTINCT ug.user_id, '3f1b6a2e-7c41-4d6a-9a51-000000000002'::uuid FROM user_groups ug
WHERE ug.role = 'owner'
  AND NOT EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = ug.user_id)
ON CONFLICT DO NOTHING;

-- Everybody else: User.
INSERT INTO user_roles (user_id, role_id)
SELECT id, '3f1b6a2e-7c41-4d6a-9a51-000000000003'::uuid FROM users
WHERE NOT EXISTS (SELECT 1 FROM user_roles ur WHERE ur.user_id = users.id)
ON CONFLICT DO NOTHING;

-- Membership roles mirror the legacy owner flag.
UPDATE user_groups SET role_id = '3f1b6a2e-7c41-4d6a-9a51-000000000002'::uuid WHERE role = 'owner' AND role_id IS NULL;
UPDATE user_groups SET role_id = '3f1b6a2e-7c41-4d6a-9a51-000000000003'::uuid WHERE role_id IS NULL;

-- +goose Down
ALTER TABLE "group_invitation_tokens" DROP COLUMN "role_id";
ALTER TABLE "user_groups" DROP COLUMN "role_id";
ALTER TABLE "users" DROP COLUMN "disabled";
DROP TABLE IF EXISTS "group_role_grants";
DROP TABLE IF EXISTS "user_roles";
DROP TABLE IF EXISTS "roles";
