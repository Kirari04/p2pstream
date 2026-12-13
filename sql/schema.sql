CREATE TABLE IF NOT EXISTS agents (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    public_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_connected_at DATETIME,
    last_disconnected_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
    , agent_version TEXT NOT NULL DEFAULT '',
    agent_commit TEXT NOT NULL DEFAULT '');

CREATE TABLE IF NOT EXISTS agent_update_management_authority (
    id INTEGER PRIMARY KEY CHECK(id = 1),
    key_id TEXT NOT NULL UNIQUE,
    public_key BLOB NOT NULL CHECK(length(public_key) = 32),
    epoch INTEGER NOT NULL CHECK(epoch > 0),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS agent_updater_identities (
    agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
    updater_key_id TEXT NOT NULL UNIQUE,
    updater_public_key BLOB NOT NULL CHECK(length(updater_public_key) = 32),
    activator_key_id TEXT NOT NULL UNIQUE,
    activator_public_key BLOB NOT NULL CHECK(length(activator_public_key) = 32),
    os TEXT NOT NULL,
    arch TEXT NOT NULL,
    updater_version TEXT NOT NULL,
    pinned_repository TEXT NOT NULL,
    authority_key_id TEXT NOT NULL,
    authority_epoch INTEGER NOT NULL CHECK(authority_epoch > 0),
    enrollment_generation INTEGER NOT NULL CHECK(enrollment_generation > 0),
    enrollment_receipt_payload BLOB NOT NULL,
    enrollment_receipt_signature BLOB NOT NULL CHECK(length(enrollment_receipt_signature) = 64),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
    last_counter INTEGER NOT NULL DEFAULT 0 CHECK(last_counter >= 0),
    last_command_sequence INTEGER NOT NULL DEFAULT 0 CHECK(last_command_sequence >= 0),
    last_root_action_counter INTEGER NOT NULL DEFAULT 0 CHECK(last_root_action_counter >= 0),
    enrolled_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at DATETIME,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS agent_updater_enrollment_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_id INTEGER NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    pinned_repository TEXT NOT NULL,
    authority_key_id TEXT NOT NULL,
    authority_epoch INTEGER NOT NULL CHECK(authority_epoch > 0),
    enrollment_generation INTEGER NOT NULL CHECK(enrollment_generation > 0),
    expires_at DATETIME NOT NULL,
    used_at DATETIME,
    receipt_expires_at DATETIME,
    updater_key_id TEXT NOT NULL DEFAULT '',
    activator_key_id TEXT NOT NULL DEFAULT '',
    os TEXT NOT NULL DEFAULT '',
    arch TEXT NOT NULL DEFAULT '',
    updater_version TEXT NOT NULL DEFAULT '',
    receipt_payload BLOB NOT NULL DEFAULT X'',
    receipt_signature BLOB NOT NULL DEFAULT X'',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_agent_updater_enrollment_tokens_agent ON agent_updater_enrollment_tokens(agent_id,expires_at);
CREATE TABLE IF NOT EXISTS agent_update_campaigns (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('running','paused','cancelled','completed')),
    generation INTEGER NOT NULL DEFAULT 1 CHECK(generation > 0),
    target_version TEXT NOT NULL,
    target_commit TEXT NOT NULL,
    manifest_sha256 TEXT NOT NULL,
    release_sequence INTEGER NOT NULL CHECK(release_sequence >= 0),
    security_epoch INTEGER NOT NULL DEFAULT 0 CHECK(security_epoch >= 0),
    minimum_updater_version TEXT NOT NULL DEFAULT '',
    minimum_tunnel_protocol INTEGER NOT NULL DEFAULT 0 CHECK(minimum_tunnel_protocol >= 0),
    maximum_tunnel_protocol INTEGER NOT NULL DEFAULT 0 CHECK(maximum_tunnel_protocol >= 0),
    artifacts_json TEXT NOT NULL,
    max_unavailable INTEGER NOT NULL CHECK(max_unavailable > 0),
    minimum_eligible_agents_per_route INTEGER NOT NULL CHECK(minimum_eligible_agents_per_route > 0),
    canary_count INTEGER NOT NULL CHECK(canary_count > 0),
    wave_size INTEGER NOT NULL CHECK(wave_size > 0),
    healthy_dwell_millis INTEGER NOT NULL CHECK(healthy_dwell_millis >= 0),
    created_by_user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    completed_at DATETIME
);
CREATE TABLE IF NOT EXISTS agent_update_assignments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    campaign_id INTEGER NOT NULL REFERENCES agent_update_campaigns(id) ON DELETE CASCADE,
    agent_id INTEGER NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    state TEXT NOT NULL CHECK(state IN ('pending','staging','staged','cordoned','activating','awaiting_tunnel','healthy_dwell','succeeded','failed','cancelled','blocked')),
    desired_action TEXT NOT NULL CHECK(desired_action IN ('none','stage','activate','rollback')),
    generation INTEGER NOT NULL DEFAULT 1 CHECK(generation > 0),
    cordoned INTEGER NOT NULL DEFAULT 0 CHECK(cordoned IN (0,1)),
    failure_code TEXT NOT NULL DEFAULT '',
    failure_detail TEXT NOT NULL DEFAULT '',
    attested_manifest_sha256 TEXT NOT NULL DEFAULT '',
    attested_binary_sha256 TEXT NOT NULL DEFAULT '',
    attested_activation_counter INTEGER NOT NULL DEFAULT 0 CHECK(attested_activation_counter >= 0),
    activation_nonce_hash TEXT NOT NULL DEFAULT '',
    authorization_action TEXT NOT NULL DEFAULT '' CHECK(authorization_action IN ('','activate','rollback')),
    authorization_server_version TEXT NOT NULL DEFAULT '',
    command_sequence INTEGER NOT NULL DEFAULT 0 CHECK(command_sequence >= 0),
    authorization_nonce BLOB NOT NULL DEFAULT X'',
    authorization_sha256 TEXT NOT NULL DEFAULT '',
    authorization_payload BLOB NOT NULL DEFAULT X'',
    authorization_signature BLOB NOT NULL DEFAULT X'',
    authorization_issued_at DATETIME,
    authorization_expires_at DATETIME,
    root_action_counter INTEGER NOT NULL DEFAULT 0 CHECK(root_action_counter >= 0),
    root_action_receipt_payload BLOB NOT NULL DEFAULT X'',
    root_action_receipt_signature BLOB NOT NULL DEFAULT X'',
    root_action_completed_at DATETIME,
    root_result_kind TEXT NOT NULL DEFAULT '' CHECK(root_result_kind IN ('','release','bootstrap')),
    root_result_manifest_sha256 TEXT NOT NULL DEFAULT '',
    root_result_version TEXT NOT NULL DEFAULT '',
    root_result_commit TEXT NOT NULL DEFAULT '',
    root_result_release_sequence INTEGER NOT NULL DEFAULT 0 CHECK(root_result_release_sequence >= 0),
    root_result_security_epoch INTEGER NOT NULL DEFAULT 0 CHECK(root_result_security_epoch >= 0),
    root_result_os TEXT NOT NULL DEFAULT '',
    root_result_arch TEXT NOT NULL DEFAULT '',
    root_result_artifact_name TEXT NOT NULL DEFAULT '',
    root_result_artifact_size INTEGER NOT NULL DEFAULT 0 CHECK(root_result_artifact_size >= 0),
    root_result_artifact_sha256 TEXT NOT NULL DEFAULT '',
    running_version TEXT NOT NULL DEFAULT '',
    running_commit TEXT NOT NULL DEFAULT '',
    observed_version TEXT NOT NULL DEFAULT '',
    observed_commit TEXT NOT NULL DEFAULT '',
    activated_at DATETIME,
    fresh_tunnel_at DATETIME,
    healthy_at DATETIME,
    last_report_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(campaign_id, agent_id)
);
CREATE INDEX IF NOT EXISTS idx_agent_update_assignments_agent_state ON agent_update_assignments(agent_id,state);
CREATE INDEX IF NOT EXISTS idx_agent_update_assignments_campaign_state ON agent_update_assignments(campaign_id,state);
CREATE INDEX IF NOT EXISTS idx_agent_update_assignments_cordoned ON agent_update_assignments(agent_id) WHERE cordoned=1;
CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_update_assignments_one_active_agent ON agent_update_assignments(agent_id) WHERE state NOT IN ('succeeded','failed','cancelled') OR (state='failed' AND desired_action='rollback');
CREATE TABLE IF NOT EXISTS agent_update_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    campaign_id INTEGER NOT NULL REFERENCES agent_update_campaigns(id) ON DELETE CASCADE,
    assignment_id INTEGER REFERENCES agent_update_assignments(id) ON DELETE CASCADE,
    agent_id INTEGER REFERENCES agents(id) ON DELETE SET NULL,
    kind TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS idx_agent_update_events_assignment ON agent_update_events(assignment_id,id DESC);

CREATE TABLE IF NOT EXISTS connections (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_id INTEGER REFERENCES agents(id),
    connected_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    disconnected_at DATETIME
);

CREATE TABLE IF NOT EXISTS agent_stats (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_id INTEGER REFERENCES agents(id),
    reported_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    memory_mb INTEGER NOT NULL,
    goroutines INTEGER NOT NULL,
    req_success INTEGER NOT NULL,
    req_client_error INTEGER NOT NULL,
    req_server_error INTEGER NOT NULL,
    req_internal_error INTEGER NOT NULL DEFAULT 0,
    bytes_rx INTEGER NOT NULL,
    bytes_tx INTEGER NOT NULL,
    cpu_percent REAL NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS proxy_request_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    occurred_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    status_code INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL,
    error_kind TEXT NOT NULL DEFAULT '',
    method TEXT NOT NULL DEFAULT '',
    host TEXT NOT NULL DEFAULT '',
    path_prefix TEXT NOT NULL DEFAULT '',
    listener_id INTEGER,
    route_target_id INTEGER,
    route_id INTEGER,
    waf_rule_id INTEGER,
    waf_action TEXT NOT NULL DEFAULT '',
    agent_id INTEGER REFERENCES agents(id),
    request_bytes INTEGER NOT NULL DEFAULT 0,
    response_bytes INTEGER NOT NULL DEFAULT 0,
    cache_rule_id INTEGER,
    cache_status TEXT NOT NULL DEFAULT '',
    cache_bytes INTEGER NOT NULL DEFAULT 0,
    retry_rule_id INTEGER,
    retry_count INTEGER NOT NULL DEFAULT 0,
    retry_outcome TEXT NOT NULL DEFAULT '',
    retry_error_kind TEXT NOT NULL DEFAULT '',
    retry_failed_agent_id INTEGER REFERENCES agents(id)
);

CREATE TABLE IF NOT EXISTS proxy_request_rollup_minutes (
    bucket_unix_millis INTEGER PRIMARY KEY,
    requests INTEGER NOT NULL DEFAULT 0,
    success INTEGER NOT NULL DEFAULT 0,
    client_error INTEGER NOT NULL DEFAULT 0,
    server_error INTEGER NOT NULL DEFAULT 0,
    internal_error INTEGER NOT NULL DEFAULT 0,
    duration_ms_sum INTEGER NOT NULL DEFAULT 0,
    max_duration_ms INTEGER NOT NULL DEFAULT 0,
    slow_requests INTEGER NOT NULL DEFAULT 0,
    request_bytes INTEGER NOT NULL DEFAULT 0,
    response_bytes INTEGER NOT NULL DEFAULT 0,
    cache_hits INTEGER NOT NULL DEFAULT 0,
    cache_misses INTEGER NOT NULL DEFAULT 0,
    cache_bypasses INTEGER NOT NULL DEFAULT 0,
    cache_stored INTEGER NOT NULL DEFAULT 0,
    cache_store_failed INTEGER NOT NULL DEFAULT 0,
    cache_hit_bytes INTEGER NOT NULL DEFAULT 0,
    cache_stored_bytes INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS proxy_retry_rollup_minutes (
    bucket_unix_millis INTEGER NOT NULL,
    retry_rule_id INTEGER NOT NULL,
    failed_agent_id INTEGER NOT NULL DEFAULT 0,
    error_kind TEXT NOT NULL DEFAULT '',
    matched_requests INTEGER NOT NULL DEFAULT 0,
    retried_requests INTEGER NOT NULL DEFAULT 0,
    retry_attempts INTEGER NOT NULL DEFAULT 0,
    recovered_requests INTEGER NOT NULL DEFAULT 0,
    exhausted_requests INTEGER NOT NULL DEFAULT 0,
    skipped_requests INTEGER NOT NULL DEFAULT 0,
    duration_ms_sum INTEGER NOT NULL DEFAULT 0,
    retried_duration_ms_sum INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (bucket_unix_millis, retry_rule_id, failed_agent_id, error_kind)
);

CREATE TABLE IF NOT EXISTS proxy_request_tuple_rollup_minutes (
    bucket_unix_millis INTEGER NOT NULL,
    listener_id INTEGER NOT NULL DEFAULT 0,
    route_target_id INTEGER NOT NULL DEFAULT 0,
    route_id INTEGER NOT NULL DEFAULT 0,
    agent_id INTEGER NOT NULL DEFAULT 0,
    error_kind TEXT NOT NULL DEFAULT '',
    status_class INTEGER NOT NULL DEFAULT 0,
    requests INTEGER NOT NULL DEFAULT 0,
    success INTEGER NOT NULL DEFAULT 0,
    client_error INTEGER NOT NULL DEFAULT 0,
    server_error INTEGER NOT NULL DEFAULT 0,
    internal_error INTEGER NOT NULL DEFAULT 0,
    duration_ms_sum INTEGER NOT NULL DEFAULT 0,
    request_bytes INTEGER NOT NULL DEFAULT 0,
    response_bytes INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (bucket_unix_millis, listener_id, route_target_id, route_id, agent_id, error_kind, status_class)
);

CREATE TABLE IF NOT EXISTS proxy_request_status_rollup_minutes (
    bucket_unix_millis INTEGER NOT NULL,
    status_code INTEGER NOT NULL,
    requests INTEGER NOT NULL DEFAULT 0,
    success INTEGER NOT NULL DEFAULT 0,
    client_error INTEGER NOT NULL DEFAULT 0,
    server_error INTEGER NOT NULL DEFAULT 0,
    internal_error INTEGER NOT NULL DEFAULT 0,
    duration_ms_sum INTEGER NOT NULL DEFAULT 0,
    request_bytes INTEGER NOT NULL DEFAULT 0,
    response_bytes INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (bucket_unix_millis, status_code)
);

CREATE TABLE IF NOT EXISTS agent_stat_rollup_minutes (
    bucket_unix_millis INTEGER PRIMARY KEY,
    samples INTEGER NOT NULL DEFAULT 0,
    req_success INTEGER NOT NULL DEFAULT 0,
    req_client_error INTEGER NOT NULL DEFAULT 0,
    req_server_error INTEGER NOT NULL DEFAULT 0,
    req_internal_error INTEGER NOT NULL DEFAULT 0,
    bytes_rx INTEGER NOT NULL DEFAULT 0,
    bytes_tx INTEGER NOT NULL DEFAULT 0,
    memory_mb_sum INTEGER NOT NULL DEFAULT 0,
    max_memory_mb INTEGER NOT NULL DEFAULT 0,
    goroutines_sum INTEGER NOT NULL DEFAULT 0,
    max_goroutines INTEGER NOT NULL DEFAULT 0,
    cpu_percent_sum REAL NOT NULL DEFAULT 0,
    max_cpu_percent REAL NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_response_templates (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL DEFAULT 'text/html; charset=utf-8',
    body TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_agent_labels (
    agent_id INTEGER NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    key TEXT NOT NULL,
    value TEXT NOT NULL,
    source TEXT NOT NULL DEFAULT 'user',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (agent_id, key)
);

CREATE TABLE IF NOT EXISTS public_listeners (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    bind_address TEXT NOT NULL DEFAULT '',
    port INTEGER NOT NULL,
    protocol TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(bind_address, port)
);

CREATE TABLE IF NOT EXISTS public_site_migrated_listeners (
    listener_id INTEGER PRIMARY KEY REFERENCES public_listeners(id) ON DELETE CASCADE,
    migrated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_access_providers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    provider_type TEXT NOT NULL DEFAULT 'forward_auth',
    enabled INTEGER NOT NULL DEFAULT 1,
    forward_auth_url TEXT NOT NULL,
    timeout_millis INTEGER NOT NULL DEFAULT 5000,
    tls_skip_verify INTEGER NOT NULL DEFAULT 0,
    subject_header TEXT NOT NULL DEFAULT 'X-Auth-Request-Preferred-Username',
    user_header TEXT NOT NULL DEFAULT 'X-Auth-Request-User',
    email_header TEXT NOT NULL DEFAULT 'X-Auth-Request-Email',
    groups_header TEXT NOT NULL DEFAULT 'X-Auth-Request-Groups',
    forwarded_headers_json TEXT NOT NULL DEFAULT '["X-Auth-Request-User","X-Auth-Request-Email","X-Auth-Request-Groups","X-Auth-Request-Preferred-Username"]',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    local_auth_mode TEXT NOT NULL DEFAULT 'form',
    local_auth_session_duration_millis INTEGER NOT NULL DEFAULT 604800000,
    local_auth_realm TEXT NOT NULL DEFAULT 'Restricted',
    local_auth_login_template_id INTEGER REFERENCES public_response_templates(id) ON DELETE RESTRICT,
    local_auth_allowed_hosts_json TEXT NOT NULL DEFAULT '[]',
    local_auth_cookie_same_site TEXT NOT NULL DEFAULT 'lax',
    local_auth_cookie_domain TEXT NOT NULL DEFAULT '',
    local_auth_cookie_secure INTEGER NOT NULL DEFAULT 0,
    local_auth_cookie_name TEXT NOT NULL DEFAULT 'p2pstream_local_auth',
    local_auth_login_username_max_failures INTEGER NOT NULL DEFAULT 5,
    local_auth_login_client_max_failures INTEGER NOT NULL DEFAULT 25,
    local_auth_login_window_millis INTEGER NOT NULL DEFAULT 900000,
    local_auth_login_block_millis INTEGER NOT NULL DEFAULT 300000,
    destination_policy_json TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_public_access_providers_local_auth_login_template_id ON public_access_providers (local_auth_login_template_id);

CREATE TABLE IF NOT EXISTS public_access_users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider_id INTEGER NOT NULL REFERENCES public_access_providers(id) ON DELETE CASCADE,
    username TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    groups_json TEXT NOT NULL DEFAULT '[]',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(provider_id, username)
);

CREATE TABLE IF NOT EXISTS public_access_sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    provider_id INTEGER NOT NULL REFERENCES public_access_providers(id) ON DELETE CASCADE,
    user_id INTEGER NOT NULL REFERENCES public_access_users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at DATETIME NOT NULL,
    revoked_at DATETIME
);

CREATE INDEX IF NOT EXISTS idx_public_access_users_provider_id ON public_access_users (provider_id);
CREATE INDEX IF NOT EXISTS idx_public_access_sessions_provider_id ON public_access_sessions (provider_id);
CREATE INDEX IF NOT EXISTS idx_public_access_sessions_user_id ON public_access_sessions (user_id);
CREATE INDEX IF NOT EXISTS idx_public_access_sessions_expires_at ON public_access_sessions (expires_at);

CREATE TABLE IF NOT EXISTS public_access_policies (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    provider_id INTEGER NOT NULL REFERENCES public_access_providers(id) ON DELETE RESTRICT,
    enabled INTEGER NOT NULL DEFAULT 1,
    required_groups_json TEXT NOT NULL DEFAULT '[]',
    group_match TEXT NOT NULL DEFAULT 'any',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS "public_sites" (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    published INTEGER NOT NULL DEFAULT 0,
    default_site INTEGER NOT NULL DEFAULT 0,
    canonical_hostname TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_site_listener_bindings (
    site_id INTEGER NOT NULL REFERENCES "public_sites"(id) ON DELETE CASCADE,
    listener_id INTEGER NOT NULL REFERENCES public_listeners(id) ON DELETE CASCADE,
    behavior TEXT NOT NULL DEFAULT 'serve' CHECK (behavior IN ('serve', 'redirect_https')),
    redirect_listener_id INTEGER REFERENCES public_listeners(id) ON DELETE RESTRICT,
    redirect_hostname TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (site_id, listener_id)
);

CREATE TABLE IF NOT EXISTS "public_site_hosts" (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    site_id INTEGER NOT NULL REFERENCES "public_sites"(id) ON DELETE CASCADE,
    hostname_pattern TEXT COLLATE NOCASE NOT NULL CHECK (
        hostname_pattern = lower(trim(hostname_pattern)) AND hostname_pattern NOT LIKE '%.'
    ),
    role TEXT NOT NULL CHECK (role IN ('primary', 'alias')),
    behavior TEXT NOT NULL CHECK (behavior IN ('serve', 'redirect')),
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(site_id, hostname_pattern),
    CHECK (role != 'primary' OR behavior = 'serve'),
    CHECK (role != 'primary' OR hostname_pattern NOT LIKE '*.%')
);

CREATE TABLE IF NOT EXISTS "public_routes" (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    listener_id INTEGER NOT NULL DEFAULT 0,
    priority INTEGER NOT NULL,
    host_pattern TEXT NOT NULL DEFAULT '',
    path_prefix TEXT NOT NULL DEFAULT '',
    target_load_balancing TEXT NOT NULL DEFAULT 'round_robin',
    is_default INTEGER NOT NULL DEFAULT 0,
    action TEXT NOT NULL DEFAULT 'forward',
    redirect_target_mode TEXT NOT NULL DEFAULT '',
    redirect_target TEXT NOT NULL DEFAULT '',
    redirect_status_code INTEGER NOT NULL DEFAULT 302,
    redirect_preserve_path_suffix INTEGER NOT NULL DEFAULT 1,
    redirect_preserve_query INTEGER NOT NULL DEFAULT 1,
    path_security_mode TEXT NOT NULL DEFAULT 'strict',
    access_policy_id INTEGER REFERENCES public_access_policies(id) ON DELETE RESTRICT,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    site_id INTEGER REFERENCES "public_sites"(id) ON DELETE RESTRICT,
    CHECK ((site_id IS NULL AND listener_id > 0) OR (site_id IS NOT NULL AND listener_id = 0))
);

CREATE TABLE IF NOT EXISTS public_route_targets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    route_id INTEGER NOT NULL REFERENCES public_routes(id) ON DELETE CASCADE,
    name TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL,
    priority_group INTEGER NOT NULL DEFAULT 0,
    weight INTEGER NOT NULL DEFAULT 100,
    enabled INTEGER NOT NULL DEFAULT 1,
    target_type TEXT NOT NULL DEFAULT 'proxy',
    url TEXT NOT NULL DEFAULT '',
    transport TEXT NOT NULL DEFAULT 'direct',
    agent_selector_json TEXT NOT NULL DEFAULT '{}',
    agent_load_balancing TEXT NOT NULL DEFAULT 'round_robin',
    tls_skip_verify INTEGER NOT NULL DEFAULT 0,
    upstream_basic_auth_enabled INTEGER NOT NULL DEFAULT 0,
    upstream_basic_auth_username TEXT NOT NULL DEFAULT '',
    upstream_basic_auth_password TEXT NOT NULL DEFAULT '',
    upstream_response_header_timeout_millis INTEGER NOT NULL DEFAULT 60000,
    health_check_enabled INTEGER NOT NULL DEFAULT 0,
    health_check_method TEXT NOT NULL DEFAULT 'GET',
    health_check_path TEXT NOT NULL DEFAULT '/',
    health_check_interval_millis INTEGER NOT NULL DEFAULT 10000,
    health_check_timeout_millis INTEGER NOT NULL DEFAULT 2000,
    health_check_healthy_threshold INTEGER NOT NULL DEFAULT 2,
    health_check_unhealthy_threshold INTEGER NOT NULL DEFAULT 2,
    health_check_expected_status_min INTEGER NOT NULL DEFAULT 200,
    health_check_expected_status_max INTEGER NOT NULL DEFAULT 399,
    static_status_code INTEGER NOT NULL DEFAULT 200,
    static_response_body TEXT NOT NULL DEFAULT '',
    static_response_body_mode TEXT NOT NULL DEFAULT 'inline',
    static_response_template_id INTEGER REFERENCES public_response_templates(id) ON DELETE RESTRICT,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    destination_policy_json TEXT NOT NULL DEFAULT '',
    UNIQUE(route_id, position)
);

CREATE TABLE IF NOT EXISTS public_route_target_upstream_headers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    target_id INTEGER NOT NULL REFERENCES public_route_targets(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    value TEXT NOT NULL,
    sensitive INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(target_id, position)
);

CREATE TABLE IF NOT EXISTS public_route_target_response_headers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    target_id INTEGER NOT NULL REFERENCES public_route_targets(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    name TEXT NOT NULL,
    value TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(target_id, position)
);

CREATE TABLE IF NOT EXISTS public_tls_dns_credentials (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    provider TEXT NOT NULL,
    cloudflare_zone_id TEXT NOT NULL,
    api_token TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_tls_certificates (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    listener_id INTEGER NOT NULL REFERENCES public_listeners(id) ON DELETE CASCADE,
    hostname_pattern TEXT NOT NULL,
    cert_path TEXT NOT NULL,
    key_path TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    source TEXT NOT NULL DEFAULT 'manual',
    acme_challenge_type TEXT NOT NULL DEFAULT '',
    acme_ca TEXT NOT NULL DEFAULT '',
    acme_email TEXT NOT NULL DEFAULT '',
    dns_credential_id INTEGER REFERENCES public_tls_dns_credentials(id),
    status TEXT NOT NULL DEFAULT 'ready',
    last_error TEXT NOT NULL DEFAULT '',
    issued_at DATETIME,
    expires_at DATETIME,
    next_renewal_at DATETIME,
    last_renewal_attempt_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_rate_limit_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    priority INTEGER NOT NULL DEFAULT 100,
    enabled INTEGER NOT NULL DEFAULT 1,
    algorithm TEXT NOT NULL,
    limit_count INTEGER NOT NULL,
    window_millis INTEGER NOT NULL,
    burst INTEGER NOT NULL DEFAULT 0,
    match_json TEXT NOT NULL DEFAULT '{}',
    key_parts_json TEXT NOT NULL DEFAULT '[]',
    response_status_code INTEGER NOT NULL DEFAULT 429,
    response_body TEXT NOT NULL DEFAULT 'Rate limit exceeded
',
    response_body_mode TEXT NOT NULL DEFAULT 'inline',
    response_body_template_id INTEGER REFERENCES public_response_templates(id) ON DELETE RESTRICT,
    response_content_type TEXT NOT NULL DEFAULT 'text/plain; charset=utf-8',
    response_headers_json TEXT NOT NULL DEFAULT '[]',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_traffic_shaper_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    priority INTEGER NOT NULL DEFAULT 100,
    enabled INTEGER NOT NULL DEFAULT 1,
    budget_scope TEXT NOT NULL DEFAULT 'per_key',
    upload_bytes_per_second INTEGER NOT NULL DEFAULT 0,
    download_bytes_per_second INTEGER NOT NULL DEFAULT 0,
    burst_bytes INTEGER NOT NULL DEFAULT 0,
    request_exempt_bytes INTEGER NOT NULL DEFAULT 0,
    response_exempt_bytes INTEGER NOT NULL DEFAULT 0,
    match_json TEXT NOT NULL DEFAULT '{}',
    key_parts_json TEXT NOT NULL DEFAULT '[]',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    protocol_scope TEXT NOT NULL DEFAULT 'all'
);

CREATE TABLE IF NOT EXISTS public_waf_captcha_providers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    provider_type TEXT NOT NULL,
    site_key TEXT NOT NULL,
    secret_key TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_waf_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    priority INTEGER NOT NULL DEFAULT 100,
    enabled INTEGER NOT NULL DEFAULT 1,
    action TEXT NOT NULL DEFAULT 'block',
    activation_mode TEXT NOT NULL DEFAULT 'always',
    match_json TEXT NOT NULL DEFAULT '{}',
    key_parts_json TEXT NOT NULL DEFAULT '[]',
    captcha_provider_id INTEGER REFERENCES public_waf_captcha_providers(id),
    captcha_pass_ttl_millis INTEGER NOT NULL DEFAULT 1800000,
    waiting_room_max_admitted_sessions INTEGER NOT NULL DEFAULT 50,
    waiting_room_admission_rate_per_second INTEGER NOT NULL DEFAULT 10,
    waiting_room_admission_session_ttl_millis INTEGER NOT NULL DEFAULT 600000,
    waiting_room_queue_poll_interval_millis INTEGER NOT NULL DEFAULT 5000,
    waiting_room_queue_timeout_millis INTEGER NOT NULL DEFAULT 1800000,
    waiting_room_page_title TEXT NOT NULL DEFAULT 'Waiting room',
    waiting_room_page_body TEXT NOT NULL DEFAULT 'Traffic is high. You will be admitted automatically.',
    trigger_request_window_millis INTEGER NOT NULL DEFAULT 10000,
    trigger_minimum_request_rate INTEGER NOT NULL DEFAULT 50,
    trigger_traffic_spike_multiplier REAL NOT NULL DEFAULT 4,
    trigger_proxy_active_requests INTEGER NOT NULL DEFAULT 100,
    trigger_route_target_active_requests INTEGER NOT NULL DEFAULT 100,
    trigger_agent_active_requests INTEGER NOT NULL DEFAULT 50,
    trigger_server_cpu_percent REAL NOT NULL DEFAULT 85,
    trigger_agent_cpu_percent REAL NOT NULL DEFAULT 85,
    trigger_minimum_active_millis INTEGER NOT NULL DEFAULT 30000,
    trigger_quiet_period_millis INTEGER NOT NULL DEFAULT 60000,
    block_response_status_code INTEGER NOT NULL DEFAULT 403,
    block_response_body TEXT NOT NULL DEFAULT 'Request blocked',
    block_response_body_mode TEXT NOT NULL DEFAULT 'inline',
    block_response_template_id INTEGER REFERENCES public_response_templates(id) ON DELETE RESTRICT,
    captcha_page_template_id INTEGER REFERENCES public_response_templates(id) ON DELETE RESTRICT,
    waiting_room_page_template_id INTEGER REFERENCES public_response_templates(id) ON DELETE RESTRICT,
    block_response_content_type TEXT NOT NULL DEFAULT 'text/plain; charset=utf-8',
    block_response_headers_json TEXT NOT NULL DEFAULT '[]',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
    , geo_mode TEXT NOT NULL DEFAULT 'disabled',
    geo_country_codes_json TEXT NOT NULL DEFAULT '[]',
    geo_unknown_behavior TEXT NOT NULL DEFAULT 'apply_rule');

CREATE TABLE IF NOT EXISTS public_waf_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    cookie_signing_secret TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_geo_ip_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 0,
    maxmind_account_id TEXT NOT NULL DEFAULT '',
    maxmind_license_key TEXT NOT NULL DEFAULT '',
    database_type TEXT NOT NULL DEFAULT '',
    database_build_at DATETIME,
    last_update_attempt_at DATETIME,
    last_update_success_at DATETIME,
    last_update_error TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO public_geo_ip_settings (id)
SELECT 1
WHERE NOT EXISTS (SELECT 1 FROM public_geo_ip_settings WHERE id = 1);

CREATE TABLE IF NOT EXISTS public_trusted_proxy_sources (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    provider TEXT NOT NULL DEFAULT 'custom',
    built_in INTEGER NOT NULL DEFAULT 0,
    enabled INTEGER NOT NULL DEFAULT 0,
    cidrs_json TEXT NOT NULL DEFAULT '[]',
    header_name TEXT NOT NULL,
    header_mode TEXT NOT NULL DEFAULT 'single_ip',
    last_refresh_attempt_at DATETIME,
    last_refresh_success_at DATETIME,
    last_refresh_error TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

INSERT INTO public_trusted_proxy_sources (name, provider, built_in, enabled, cidrs_json, header_name, header_mode)
SELECT 'Cloudflare', 'cloudflare', 1, 0, '[]', 'CF-Connecting-IP', 'single_ip'
WHERE NOT EXISTS (SELECT 1 FROM public_trusted_proxy_sources WHERE provider = 'cloudflare' AND built_in = 1);

INSERT INTO public_trusted_proxy_sources (name, provider, built_in, enabled, cidrs_json, header_name, header_mode)
SELECT 'Bunny', 'bunny', 1, 0, '[]', 'X-Real-IP', 'single_ip'
WHERE NOT EXISTS (SELECT 1 FROM public_trusted_proxy_sources WHERE provider = 'bunny' AND built_in = 1);

INSERT INTO public_trusted_proxy_sources (name, provider, built_in, enabled, cidrs_json, header_name, header_mode)
SELECT 'CloudFront', 'cloudfront', 1, 0, '[]', 'X-Forwarded-For', 'trusted_chain'
WHERE NOT EXISTS (SELECT 1 FROM public_trusted_proxy_sources WHERE provider = 'cloudfront' AND built_in = 1);

CREATE TABLE IF NOT EXISTS public_cache_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 1,
    max_disk_bytes INTEGER NOT NULL DEFAULT 1073741824,
    max_memory_bytes INTEGER NOT NULL DEFAULT 134217728,
    memory_hot_object_max_bytes INTEGER NOT NULL DEFAULT 262144,
    max_entries INTEGER NOT NULL DEFAULT 100000,
    cleanup_interval_millis INTEGER NOT NULL DEFAULT 60000,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_cache_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    priority INTEGER NOT NULL DEFAULT 100,
    enabled INTEGER NOT NULL DEFAULT 1,
    match_json TEXT NOT NULL DEFAULT '{}',
    route_ids_json TEXT NOT NULL DEFAULT '[]',
    target_ids_json TEXT NOT NULL DEFAULT '[]',
    scope TEXT NOT NULL DEFAULT 'selected_backend',
    ttl_mode TEXT NOT NULL DEFAULT 'fixed',
    ttl_millis INTEGER NOT NULL DEFAULT 3600000,
    query_mode TEXT NOT NULL DEFAULT 'full',
    query_params_json TEXT NOT NULL DEFAULT '[]',
    vary_headers_json TEXT NOT NULL DEFAULT '["Accept-Encoding"]',
    cache_status_codes_json TEXT NOT NULL DEFAULT '[200,203,204,301,308]',
    max_object_bytes INTEGER NOT NULL DEFAULT 104857600,
    add_cache_status_header INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS public_retry_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    priority INTEGER NOT NULL DEFAULT 100,
    enabled INTEGER NOT NULL DEFAULT 1,
    methods_json TEXT NOT NULL DEFAULT '["GET","HEAD"]',
    max_retries INTEGER NOT NULL DEFAULT 1,
    failure_mode TEXT NOT NULL DEFAULT 'connection_failures',
    body_mode TEXT NOT NULL DEFAULT 'never',
    max_replay_body_bytes INTEGER NOT NULL DEFAULT 0,
    route_ids_json TEXT NOT NULL DEFAULT '[]',
    target_ids_json TEXT NOT NULL DEFAULT '[]',
    match_json TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    retry_status_codes_json TEXT NOT NULL DEFAULT '[]',
    response_body_mode TEXT NOT NULL DEFAULT 'stream',
    max_buffered_response_body_bytes INTEGER NOT NULL DEFAULT 0,
    max_buffered_response_wait_millis INTEGER NOT NULL DEFAULT 30000
);

CREATE TABLE IF NOT EXISTS public_cache_entries (
    key_digest TEXT PRIMARY KEY,
    rule_id INTEGER NOT NULL REFERENCES public_cache_rules(id) ON DELETE CASCADE,
    scope TEXT NOT NULL,
    listener_protocol TEXT NOT NULL,
    host TEXT NOT NULL,
    path TEXT NOT NULL,
    query_key TEXT NOT NULL,
    route_id INTEGER,
    route_target_id INTEGER,
    method TEXT NOT NULL DEFAULT 'GET',
    vary_headers_json TEXT NOT NULL DEFAULT '[]',
    response_headers_json TEXT NOT NULL DEFAULT '[]',
    status_code INTEGER NOT NULL,
    body_path TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    stored_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S+00:00', 'now')),
    expires_at DATETIME NOT NULL,
    last_accessed_at DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S+00:00', 'now')),
    hit_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS users (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    disabled_at DATETIME
);

CREATE TABLE IF NOT EXISTS sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash TEXT NOT NULL UNIQUE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at DATETIME NOT NULL,
    revoked_at DATETIME
);

CREATE TABLE IF NOT EXISTS management_access_tokens (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    token_hash TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL DEFAULT 'admin',
    enabled INTEGER NOT NULL DEFAULT 1,
    expires_at DATETIME,
    last_used_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS environments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE,
    management_url TEXT NOT NULL,
    transport TEXT NOT NULL DEFAULT 'direct',
    agent_id INTEGER REFERENCES agents(id) ON DELETE SET NULL,
    access_token TEXT NOT NULL,
    trusted_certificate_pem TEXT NOT NULL DEFAULT '',
    trusted_certificate_sha256 TEXT NOT NULL DEFAULT '',
    trusted_certificate_subject TEXT NOT NULL DEFAULT '',
    trusted_certificate_not_after DATETIME,
    last_observed_certificate_pem TEXT NOT NULL DEFAULT '',
    last_observed_certificate_sha256 TEXT NOT NULL DEFAULT '',
    response_header_timeout_millis INTEGER NOT NULL DEFAULT 10000,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_checked_at DATETIME,
    last_error TEXT NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_environments_agent_id
ON environments (agent_id);

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_occurred_at
ON proxy_request_events (occurred_at);

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_listener_id
ON proxy_request_events (listener_id)
WHERE listener_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_route_id
ON proxy_request_events (route_id)
WHERE route_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_route_target_id
ON proxy_request_events (route_target_id)
WHERE route_target_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_agent_id
ON proxy_request_events (agent_id)
WHERE agent_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_recent_problem
ON proxy_request_events (occurred_at DESC)
WHERE status_code >= 400 OR error_kind != '' OR retry_count > 0;

CREATE INDEX IF NOT EXISTS idx_public_retry_rules_priority
ON public_retry_rules (priority, id);

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_retry_rule_id
ON proxy_request_events (retry_rule_id)
WHERE retry_rule_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proxy_retry_rollup_rule
ON proxy_retry_rollup_minutes (retry_rule_id, bucket_unix_millis);

CREATE INDEX IF NOT EXISTS idx_proxy_retry_rollup_failed_agent
ON proxy_retry_rollup_minutes (failed_agent_id, bucket_unix_millis)
WHERE failed_agent_id != 0;

CREATE INDEX IF NOT EXISTS idx_proxy_retry_rollup_error_kind
ON proxy_retry_rollup_minutes (error_kind, bucket_unix_millis)
WHERE error_kind != '';

CREATE INDEX IF NOT EXISTS idx_public_routes_listener_priority
ON public_routes (listener_id, priority, id);

CREATE INDEX IF NOT EXISTS idx_public_routes_site_priority
ON public_routes (site_id, priority, id)
WHERE site_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_public_sites_name
ON public_sites (name, id);

CREATE INDEX IF NOT EXISTS idx_public_site_listener_bindings_listener
ON public_site_listener_bindings (listener_id, site_id);

CREATE INDEX IF NOT EXISTS idx_public_site_listener_bindings_redirect
ON public_site_listener_bindings (redirect_listener_id, site_id)
WHERE redirect_listener_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_public_site_hosts_one_primary
ON public_site_hosts (site_id)
WHERE role = 'primary';

CREATE INDEX IF NOT EXISTS idx_public_site_hosts_site
ON public_site_hosts (site_id, role, id);

CREATE TRIGGER IF NOT EXISTS trg_public_routes_legacy_listener_insert
BEFORE INSERT ON public_routes
WHEN NEW.site_id IS NULL AND NOT EXISTS (
    SELECT 1 FROM public_listeners l WHERE l.id = NEW.listener_id
)
BEGIN
    SELECT RAISE(ABORT, 'standalone route listener does not exist');
END;

CREATE TRIGGER IF NOT EXISTS trg_public_routes_legacy_listener_update
BEFORE UPDATE OF site_id, listener_id ON public_routes
WHEN NEW.site_id IS NULL AND NOT EXISTS (
    SELECT 1 FROM public_listeners l WHERE l.id = NEW.listener_id
)
BEGIN
    SELECT RAISE(ABORT, 'standalone route listener does not exist');
END;

CREATE TRIGGER IF NOT EXISTS trg_public_routes_migrated_listener_insert
BEFORE INSERT ON public_routes
WHEN NEW.site_id IS NULL AND EXISTS (
    SELECT 1 FROM public_site_migrated_listeners m WHERE m.listener_id = NEW.listener_id
)
BEGIN
    SELECT RAISE(ABORT, 'listener requires Site-owned routes');
END;

CREATE TRIGGER IF NOT EXISTS trg_public_site_migrated_listeners_no_standalone_insert
BEFORE INSERT ON public_site_migrated_listeners
WHEN EXISTS (
    SELECT 1 FROM public_routes r WHERE r.listener_id = NEW.listener_id AND r.site_id IS NULL
)
BEGIN
    SELECT RAISE(ABORT, 'listener still has standalone routes');
END;

CREATE TRIGGER IF NOT EXISTS trg_public_site_migrated_listeners_no_standalone_update
BEFORE UPDATE OF listener_id ON public_site_migrated_listeners
WHEN EXISTS (
    SELECT 1 FROM public_routes r WHERE r.listener_id = NEW.listener_id AND r.site_id IS NULL
)
BEGIN
    SELECT RAISE(ABORT, 'listener still has standalone routes');
END;

CREATE TRIGGER IF NOT EXISTS trg_public_routes_migrated_listener_update
BEFORE UPDATE OF site_id, listener_id ON public_routes
WHEN NEW.site_id IS NULL AND EXISTS (
    SELECT 1 FROM public_site_migrated_listeners m WHERE m.listener_id = NEW.listener_id
)
BEGIN
    SELECT RAISE(ABORT, 'listener requires Site-owned routes');
END;

CREATE TRIGGER IF NOT EXISTS trg_public_listener_delete_standalone_routes
BEFORE DELETE ON public_listeners
BEGIN
    DELETE FROM public_routes WHERE listener_id = OLD.id AND site_id IS NULL;
END;

CREATE INDEX IF NOT EXISTS idx_public_routes_access_policy_id
ON public_routes (access_policy_id);

CREATE INDEX IF NOT EXISTS idx_public_access_policies_provider_id
ON public_access_policies (provider_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_public_routes_one_default_per_listener
ON public_routes (listener_id)
WHERE is_default = 1 AND site_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_public_routes_one_default_per_site
ON public_routes (site_id)
WHERE is_default = 1 AND site_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public_site_migration_route_mappings (
    source_route_id INTEGER NOT NULL,
    destination_site_id INTEGER NOT NULL REFERENCES public_sites(id) ON DELETE CASCADE,
    destination_route_id INTEGER NOT NULL REFERENCES public_routes(id) ON DELETE CASCADE,
    copied INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(source_route_id, destination_site_id)
);

CREATE TABLE IF NOT EXISTS public_site_migration_target_mappings (
    source_target_id INTEGER NOT NULL,
    destination_route_id INTEGER NOT NULL REFERENCES public_routes(id) ON DELETE CASCADE,
    destination_target_id INTEGER NOT NULL REFERENCES public_route_targets(id) ON DELETE CASCADE,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(source_target_id, destination_route_id)
);

CREATE INDEX IF NOT EXISTS idx_public_response_templates_kind
ON public_response_templates (kind, name);

CREATE INDEX IF NOT EXISTS idx_public_agent_labels_key_value
ON public_agent_labels (key, value);

CREATE INDEX IF NOT EXISTS idx_public_route_targets_route_position
ON public_route_targets (route_id, position);

CREATE INDEX IF NOT EXISTS idx_public_route_targets_route_group
ON public_route_targets (route_id, priority_group, position);

CREATE INDEX IF NOT EXISTS idx_public_route_target_upstream_headers_target_position
ON public_route_target_upstream_headers (target_id, position);

CREATE INDEX IF NOT EXISTS idx_public_route_target_response_headers_target_position
ON public_route_target_response_headers (target_id, position);

CREATE INDEX IF NOT EXISTS idx_public_tls_certificates_listener_id
ON public_tls_certificates (listener_id);

CREATE INDEX IF NOT EXISTS idx_public_tls_certificates_dns_credential_id
ON public_tls_certificates (dns_credential_id);

CREATE INDEX IF NOT EXISTS idx_public_rate_limit_rules_priority
ON public_rate_limit_rules (priority, id);

CREATE INDEX IF NOT EXISTS idx_public_rate_limit_rules_response_body_template_id
ON public_rate_limit_rules (response_body_template_id);

CREATE INDEX IF NOT EXISTS idx_public_traffic_shaper_rules_priority
ON public_traffic_shaper_rules (priority, id);

CREATE INDEX IF NOT EXISTS idx_public_waf_rules_priority
ON public_waf_rules (priority, id);

CREATE INDEX IF NOT EXISTS idx_public_waf_rules_captcha_provider_id
ON public_waf_rules (captcha_provider_id);

CREATE INDEX IF NOT EXISTS idx_public_waf_rules_block_response_template_id
ON public_waf_rules (block_response_template_id);

CREATE INDEX IF NOT EXISTS idx_public_waf_rules_captcha_page_template_id
ON public_waf_rules (captcha_page_template_id);

CREATE INDEX IF NOT EXISTS idx_public_waf_rules_waiting_room_page_template_id
ON public_waf_rules (waiting_room_page_template_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_public_trusted_proxy_sources_builtin_provider
ON public_trusted_proxy_sources (provider)
WHERE built_in = 1;

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_waf_rule_id
ON proxy_request_events (waf_rule_id)
WHERE waf_rule_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_proxy_request_events_cache_rule_id
ON proxy_request_events (cache_rule_id)
WHERE cache_rule_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_public_cache_rules_priority
ON public_cache_rules (priority, id);

CREATE INDEX IF NOT EXISTS idx_public_cache_entries_rule_id
ON public_cache_entries (rule_id);

CREATE INDEX IF NOT EXISTS idx_public_cache_entries_route_target_id
ON public_cache_entries (route_target_id);

CREATE INDEX IF NOT EXISTS idx_public_cache_entries_expires_at
ON public_cache_entries (expires_at);

CREATE INDEX IF NOT EXISTS idx_public_cache_entries_last_accessed_at
ON public_cache_entries (last_accessed_at);

CREATE INDEX IF NOT EXISTS idx_agent_stats_reported_at
ON agent_stats (reported_at);

CREATE INDEX IF NOT EXISTS idx_agent_stats_agent_id
ON agent_stats (agent_id);

CREATE INDEX IF NOT EXISTS idx_connections_agent_id
ON connections (agent_id);

CREATE INDEX IF NOT EXISTS idx_connections_connected_at
ON connections (connected_at);

CREATE INDEX IF NOT EXISTS idx_connections_disconnected_at
ON connections (disconnected_at);

CREATE TABLE IF NOT EXISTS management_agent_trust_reports (
    agent_id INTEGER PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
    installed_generation INTEGER NOT NULL DEFAULT 0,
    installed_bundle_sha256 TEXT NOT NULL DEFAULT '',
    install_state TEXT NOT NULL DEFAULT 'unsupported',
    error_code TEXT NOT NULL DEFAULT '',
    error_detail TEXT NOT NULL DEFAULT '',
    agent_version TEXT NOT NULL DEFAULT '',
    capabilities_json TEXT NOT NULL DEFAULT '[]',
    reported_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_management_agent_trust_reports_reported_at
ON management_agent_trust_reports (reported_at);
