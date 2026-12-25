-- +goose Up
create table if not exists passkey_credentials
(
    id               uuid     not null
        primary key,
    created_at       datetime not null,
    updated_at       datetime not null,
    name             text     not null,
    credential_id    blob     not null,
    public_key       blob     not null,
    attestation_type text     not null default '',
    transports       json,
    aaguid           blob,
    sign_count       integer  not null default 0,
    clone_warning    bool     not null default false,
    user_present     bool     not null default false,
    user_verified    bool     not null default false,
    backup_eligible  bool     not null default false,
    backup_state     bool     not null default false,
    attachment       text     not null default '',
    last_used_at     datetime,
    user_id          uuid     not null
        constraint passkey_credentials_users_passkey_credentials
            references users
            on delete cascade
);

create unique index if not exists passkey_credentials_credential_id_key
    on passkey_credentials (credential_id);

create index if not exists passkeycredential_credential_id
    on passkey_credentials (credential_id);

create index if not exists passkeycredential_user_id
    on passkey_credentials (user_id);

create table if not exists passkey_challenges
(
    id           uuid     not null
        primary key,
    created_at   datetime not null,
    updated_at   datetime not null,
    token        blob     not null,
    purpose      text     not null,
    user_id      uuid
        constraint passkey_challenges_users_passkey_challenges
            references users
            on delete cascade,
    binding_hash blob,
    session_data blob     not null,
    expires_at   datetime not null
);

create unique index if not exists passkey_challenges_token_key
    on passkey_challenges (token);

create index if not exists passkeychallenge_token
    on passkey_challenges (token);

create index if not exists passkeychallenge_expires_at
    on passkey_challenges (expires_at);

create index if not exists passkeychallenge_user_id_purpose
    on passkey_challenges (user_id, purpose);

-- +goose Down
drop table if exists passkey_challenges;
drop table if exists passkey_credentials;
