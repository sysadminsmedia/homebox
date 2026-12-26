-- +goose Up
-- Workload identity federation. A federated credential is a per-user trust
-- rule (issuer + subject + audience + optional claim conditions). Workloads
-- holding a matching external OIDC token exchange it for a short-lived
-- federated token, stored hashed, that acts as the owning user.
create table if not exists federated_credentials
(
    id               uuid     not null
        primary key,
    created_at       datetime not null,
    updated_at       datetime not null,
    name             text     not null,
    issuer           text     not null,
    subject          text     not null,
    audience         text     not null,
    claim_conditions json,
    last_used_at     datetime,
    user_id          uuid     not null
        constraint federated_credentials_users_federated_credentials
            references users
            on delete cascade
);

create index if not exists federatedcredential_user_id
    on federated_credentials (user_id);

create table if not exists federated_tokens
(
    id            uuid     not null
        primary key,
    created_at    datetime not null,
    updated_at    datetime not null,
    token         blob     not null,
    expires_at    datetime not null,
    credential_id uuid     not null
        constraint federated_tokens_federated_credentials_tokens
            references federated_credentials
            on delete cascade
);

create unique index if not exists federated_tokens_token_key
    on federated_tokens (token);

create index if not exists federatedtoken_token
    on federated_tokens (token);

create index if not exists federatedtoken_expires_at
    on federated_tokens (expires_at);

-- +goose Down
drop table if exists federated_tokens;
drop table if exists federated_credentials;
