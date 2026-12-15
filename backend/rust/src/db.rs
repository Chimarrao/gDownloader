use anyhow::Result;
use rusqlite::{params, params_from_iter, types::Value, Connection, OptionalExtension};
use std::collections::HashMap;

use crate::migrations::MIGRATIONS;
#[cfg(test)]
use crate::migrations::column_exists;
use crate::models::{
    ArchivePassword, CachedFileInfo, Download, DownloadEvent, DownloadStatus, DuplicateDownload,
    DuplicateGroup, FileChildInfo, HistoryItem, LegacyConfigMigration, PublicSettings,
    SecureSettings,
};

pub fn init(db_path: &str) -> Result<Connection> {
    if let Some(parent) = std::path::Path::new(db_path).parent() {
        std::fs::create_dir_all(parent)?;
    }

    let mut conn = Connection::open(db_path)?;
    conn.execute_batch(
        "PRAGMA journal_mode=WAL;
         PRAGMA foreign_keys=ON;
         -- Faz checkpoint automático a cada ~1000 páginas e LIMITA o WAL a 64MB.
         -- Sem isso o WAL crescia sem parar (chegou a 565MB), pesando e arriscando
         -- corromper. journal_size_limit trunca o WAL de volta após cada checkpoint.
         PRAGMA wal_autocheckpoint=1000;
         PRAGMA journal_size_limit=67108864;
         PRAGMA busy_timeout=5000;
         CREATE TABLE IF NOT EXISTS schema_migrations (
             version     INTEGER PRIMARY KEY,
             name        TEXT NOT NULL,
             applied_at  INTEGER NOT NULL
         );",
    )?;
    apply_migrations(&mut conn)?;
    reindex_history_fts(&conn)?;
    conn.execute_batch(
        "PRAGMA journal_mode=WAL;
         PRAGMA foreign_keys=ON;
         PRAGMA journal_size_limit=67108864;",
    )?;
    // Consolida/limpa qualquer WAL herdado de sessões anteriores (inclusive o
    // gigante). Ignora erro (ex.: leitor concorrente) — é só higiene.
    let _ = conn.execute_batch("PRAGMA wal_checkpoint(TRUNCATE);");
    Ok(conn)
}

/// Faz um checkpoint TRUNCATE do WAL (mantém o arquivo pequeno). Chamado
/// periodicamente pelo backend. Nunca propaga erro (é higiene, não crítico).
pub fn checkpoint_wal(conn: &Connection) {
    let _ = conn.execute_batch("PRAGMA wal_checkpoint(TRUNCATE);");
}

fn apply_migrations(conn: &mut Connection) -> Result<()> {
    let applied = {
        let mut stmt = conn.prepare("SELECT version FROM schema_migrations ORDER BY version ASC")?;
        let rows = stmt
            .query_map([], |row| row.get::<_, i64>(0))?
            .filter_map(|row| row.ok())
            .collect::<std::collections::HashSet<_>>();
        rows
    };

    for migration in MIGRATIONS {
        if applied.contains(&migration.version) {
            continue;
        }

        let tx = conn.transaction()?;
        (migration.apply)(&tx)?;
        tx.execute(
            "INSERT INTO schema_migrations (version, name, applied_at) VALUES (?1, ?2, ?3)",
            params![migration.version, migration.name, now_secs()],
        )?;
        tx.commit()?;
    }

    Ok(())
}

fn now_secs() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .unwrap_or_default()
        .as_secs() as i64
}

fn history_host(url: &str) -> String {
    let without_scheme = url.split_once("://").map(|(_, rest)| rest).unwrap_or(url);
    let authority = without_scheme.split('/').next().unwrap_or_default();
    let host_port = authority.rsplit('@').next().unwrap_or(authority);
    host_port
        .split(':')
        .next()
        .unwrap_or_default()
        .trim()
        .trim_start_matches("www.")
        .to_lowercase()
}

fn fts_match_query(raw: &str) -> Option<String> {
    let terms = raw
        .split_whitespace()
        .filter_map(|term| {
            let cleaned = term
                .chars()
                .filter(|ch| ch.is_alphanumeric() || matches!(ch, '.' | '-' | '_' | '@'))
                .collect::<String>();
            if cleaned.is_empty() {
                None
            } else {
                Some(format!("\"{}\"*", cleaned.replace('"', "\"\"")))
            }
        })
        .collect::<Vec<_>>();
    if terms.is_empty() {
        None
    } else {
        Some(terms.join(" "))
    }
}

fn reindex_history_fts(conn: &Connection) -> Result<()> {
    {
        let mut stmt = conn.prepare("SELECT id, url FROM download_history WHERE host = ''")?;
        let rows = stmt
            .query_map([], |row| Ok((row.get::<_, String>(0)?, row.get::<_, String>(1)?)))?
            .filter_map(|row| row.ok())
            .collect::<Vec<_>>();
        for (id, url) in rows {
            conn.execute(
                "UPDATE download_history SET host = ?1 WHERE id = ?2",
                params![history_host(&url), id],
            )?;
        }
    }
    conn.execute("DELETE FROM history_fts", [])?;
    conn.execute(
        "INSERT INTO history_fts(rowid, filename, url, host)
         SELECT rowid, title, url, host FROM download_history",
        [],
    )?;
    Ok(())
}

fn status_str(s: &DownloadStatus) -> &'static str {
    match s {
        DownloadStatus::Pending => "pending",
        DownloadStatus::Downloading => "downloading",
        DownloadStatus::Verifying => "verifying",
        DownloadStatus::Paused => "paused",
        DownloadStatus::Complete => "complete",
        DownloadStatus::Corrupted => "corrupted",
        DownloadStatus::Error => "error",
        DownloadStatus::Cancelled => "cancelled",
        DownloadStatus::RateLimited => "rate_limited",
        DownloadStatus::WaitingCaptcha => "waiting_captcha",
        DownloadStatus::DiskFull => "disk_full",
    }
}

fn parse_status(raw: &str) -> DownloadStatus {
    match raw {
        "pending" => DownloadStatus::Pending,
        "downloading" => DownloadStatus::Downloading,
        "verifying" => DownloadStatus::Verifying,
        "paused" => DownloadStatus::Paused,
        "complete" => DownloadStatus::Complete,
        "corrupted" => DownloadStatus::Corrupted,
        "error" => DownloadStatus::Error,
        "cancelled" => DownloadStatus::Cancelled,
        "rate_limited" => DownloadStatus::RateLimited,
        "waiting_captcha" => DownloadStatus::WaitingCaptcha,
        "disk_full" => DownloadStatus::DiskFull,
        _ => DownloadStatus::Pending,
    }
}

fn to_json<T: serde::Serialize>(value: &T) -> Option<String> {
    serde_json::to_string(value).ok()
}

pub fn upsert(conn: &Connection, d: &Download) -> Result<()> {
    conn.execute(
        "INSERT INTO downloads
             (id, url, provider, identity_key, filename, dest_path, size, bytes_downloaded,
             status, is_folder, children_json, max_retries, speed_limit_kib,
              parallel_parts, selected_children_json, expected_hash_json,
              error, retry_count, retry_at, captcha_type, captcha_sitekey,
              captcha_page_url, captcha_token, priority, created_at, started_at,
              completed_at, last_progress_at, pinned, network_route_json, auto_tor_on_limit, duration_secs,
              thumbnail_url, thumbnail_data, channel_name, channel_thumbnail_url, updated_at, error_kind, tor_required)
         VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,?13,?14,?15,?16,?17,?18,?19,?20,?21,?22,?23,?24,?25,?26,?27,?28,?29,?30,?31,?32,?34,?35,?36,?37,?33,?38,?39)
         ON CONFLICT(id) DO UPDATE SET
             url                    = excluded.url,
             provider               = excluded.provider,
             identity_key           = excluded.identity_key,
             filename               = excluded.filename,
             dest_path              = excluded.dest_path,
             size                   = excluded.size,
             bytes_downloaded       = excluded.bytes_downloaded,
             status                 = excluded.status,
             is_folder              = excluded.is_folder,
             children_json          = excluded.children_json,
             max_retries            = excluded.max_retries,
             speed_limit_kib        = excluded.speed_limit_kib,
             parallel_parts         = excluded.parallel_parts,
             selected_children_json = excluded.selected_children_json,
             expected_hash_json     = excluded.expected_hash_json,
             error                  = excluded.error,
             error_kind             = excluded.error_kind,
             retry_count            = excluded.retry_count,
             retry_at               = excluded.retry_at,
             captcha_type           = excluded.captcha_type,
             captcha_sitekey        = excluded.captcha_sitekey,
             captcha_page_url       = excluded.captcha_page_url,
             captcha_token          = excluded.captcha_token,
             priority               = excluded.priority,
             started_at             = excluded.started_at,
             completed_at           = excluded.completed_at,
             last_progress_at       = excluded.last_progress_at,
             pinned                 = excluded.pinned,
             network_route_json     = excluded.network_route_json,
             auto_tor_on_limit      = excluded.auto_tor_on_limit,
             tor_required           = excluded.tor_required,
             duration_secs          = excluded.duration_secs,
             thumbnail_url          = excluded.thumbnail_url,
             thumbnail_data         = excluded.thumbnail_data,
             channel_name           = excluded.channel_name,
             channel_thumbnail_url  = excluded.channel_thumbnail_url,
             updated_at             = excluded.updated_at",
        params![
            d.id,
            d.url,
            d.provider,
            d.identity_key,
            d.filename,
            d.dest_path,
            d.size as i64,
            d.bytes_downloaded as i64,
            status_str(&d.status),
            if d.is_folder { 1 } else { 0 },
            to_json(&d.children),
            d.max_retries as i64,
            d.speed_limit_kib as i64,
            d.parallel_parts as i64,
            to_json(&d.selected_children),
            to_json(&d.expected_hash),
            d.error,
            d.retry_count as i64,
            d.retry_at.map(|x| x as i64),
            d.captcha_type,
            d.captcha_sitekey,
            d.captcha_page_url,
            d.captcha_token,
            d.priority,
            d.created_at as i64,
            d.started_at.map(|value| value as i64),
            d.completed_at.map(|value| value as i64),
            d.last_progress_at.map(|value| value as i64),
            if d.pinned { 1i64 } else { 0i64 },
            to_json(&d.network_route),
            if d.auto_tor_on_limit { 1i64 } else { 0i64 },
            d.duration_secs.map(|value| value as i64),
            now_secs(),
            d.thumbnail_url,
            d.thumbnail_data,
            d.channel_name,
            d.channel_thumbnail_url,
            d.error_kind,
            if d.tor_required { 1i64 } else { 0i64 },
        ],
    )?;
    Ok(())
}

pub fn delete(conn: &Connection, id: &str) -> Result<()> {
    conn.execute("DELETE FROM downloads WHERE id=?1", params![id])?;
    Ok(())
}

pub fn delete_finished(conn: &Connection) -> Result<()> {
    // Apaga concluídos e falhas SEM progresso recuperável. Downloads
    // interrompidos com bytes parciais (que o usuário pode retomar) são mantidos
    // — espelha o retain em clear_finished_downloads.
    conn.execute(
        "DELETE FROM downloads
         WHERE status = 'complete'
            OR (status IN ('cancelled','error','corrupted','disk_full')
                AND (bytes_downloaded = 0 OR (size > 0 AND bytes_downloaded >= size)))",
        [],
    )?;
    Ok(())
}

pub fn insert_download_event(
    conn: &Connection,
    download_id: &str,
    kind: &str,
    message: &str,
) -> Result<()> {
    conn.execute(
        "INSERT INTO download_events (download_id, kind, message, created_at)
         VALUES (?1, ?2, ?3, ?4)",
        params![download_id, kind, message, now_secs()],
    )?;
    Ok(())
}

pub fn list_download_events(conn: &Connection, download_id: &str, limit: usize) -> Result<Vec<DownloadEvent>> {
    let mut stmt = conn.prepare(
        "SELECT id, download_id, kind, message, created_at
         FROM download_events
         WHERE download_id = ?1
         ORDER BY created_at DESC
         LIMIT ?2",
    )?;
    let rows = stmt
        .query_map(params![download_id, limit.min(200) as i64], |row| {
            Ok(DownloadEvent {
                id: row.get(0)?,
                download_id: row.get(1)?,
                kind: row.get(2)?,
                message: row.get(3)?,
                created_at: row.get::<_, i64>(4)? as u64,
            })
        })?
        .filter_map(|row| row.ok())
        .collect();
    Ok(rows)
}

pub fn list_archive_passwords(conn: &Connection, limit: usize) -> Result<Vec<ArchivePassword>> {
    let mut stmt = conn.prepare(
        "SELECT password, success_count, last_used_at, source
         FROM archive_passwords
         ORDER BY success_count DESC, COALESCE(last_used_at, 0) DESC, password ASC
         LIMIT ?1",
    )?;
    let rows = stmt
        .query_map(params![limit.min(500) as i64], |row| {
            Ok(ArchivePassword {
                password: row.get(0)?,
                success_count: row.get::<_, i64>(1)? as u64,
                last_used_at: row.get::<_, Option<i64>>(2)?.map(|value| value as u64),
                source: row.get(3)?,
            })
        })?
        .filter_map(|row| row.ok())
        .collect();
    Ok(rows)
}

pub fn add_archive_password(conn: &Connection, password: &str, source: &str) -> Result<()> {
    let normalized = password.trim();
    if normalized.is_empty() {
        return Ok(());
    }
    conn.execute(
        "INSERT INTO archive_passwords (password, success_count, last_used_at, source)
         VALUES (?1, 0, NULL, ?2)
         ON CONFLICT(password) DO UPDATE SET
             source = CASE
                 WHEN archive_passwords.source = 'auto' THEN archive_passwords.source
                 ELSE excluded.source
             END",
        params![normalized, source],
    )?;
    Ok(())
}

pub fn record_archive_password_success(conn: &Connection, password: &str, source: &str) -> Result<()> {
    let normalized = password.trim();
    if normalized.is_empty() {
        return Ok(());
    }
    conn.execute(
        "INSERT INTO archive_passwords (password, success_count, last_used_at, source)
         VALUES (?1, 1, ?2, ?3)
         ON CONFLICT(password) DO UPDATE SET
             success_count = archive_passwords.success_count + 1,
             last_used_at = excluded.last_used_at,
             source = excluded.source",
        params![normalized, now_secs(), source],
    )?;
    Ok(())
}

pub fn delete_archive_password(conn: &Connection, password: &str) -> Result<()> {
    conn.execute("DELETE FROM archive_passwords WHERE password = ?1", params![password])?;
    Ok(())
}

/// package_id de cada download, como está no SQLite.
///
/// O sidecar Go grava o pacote direto na tabela (POST /packages/.../assign)
/// e não enxerga o HashMap em memória do Rust. O upsert de progresso também
/// não mexe nessa coluna, de propósito, para não apagar o valor do Go.
/// Quem serve GET /downloads é a memória — sem reler a coluna, a UI perde
/// o grupo até o processo reiniciar e o load_all_downloads rodar de novo.
pub fn load_package_ids(conn: &Connection) -> Result<HashMap<String, Option<String>>> {
    let mut stmt = conn.prepare("SELECT id, package_id FROM downloads")?;
    let rows = stmt.query_map([], |row| {
        Ok((row.get::<_, String>(0)?, row.get::<_, Option<String>>(1)?))
    })?;
    let mut ids = HashMap::new();
    for row in rows {
        let (id, package_id) = row?;
        ids.insert(id, package_id);
    }
    Ok(ids)
}

/// Copia o package_id do banco para os downloads que já estão na memória.
/// Não cria download novo: quem não está no mapa continua fora da lista.
pub fn apply_package_ids(
    downloads: &mut HashMap<String, Download>,
    from_db: &HashMap<String, Option<String>>,
) {
    for (id, package_id) in from_db {
        if let Some(download) = downloads.get_mut(id) {
            download.package_id.clone_from(package_id);
        }
    }
}

pub fn load_all_downloads(conn: &Connection) -> Result<Vec<Download>> {
    let mut stmt = conn.prepare(
        "SELECT id, url, provider, identity_key, filename, dest_path, size, bytes_downloaded, status,
                is_folder, children_json, retry_count, max_retries, speed_limit_kib,
                parallel_parts, selected_children_json, expected_hash_json, retry_at,
                captcha_type, captcha_sitekey, captcha_page_url, captcha_token,
                error, priority, created_at, started_at, completed_at, last_progress_at,
                COALESCE(pinned, 0) as pinned, package_id, network_route_json,
                COALESCE(auto_tor_on_limit, 0) as auto_tor_on_limit, duration_secs,
                thumbnail_url, thumbnail_data, channel_name, channel_thumbnail_url,
                error_kind, COALESCE(tor_required, 0) as tor_required
         FROM downloads
         ORDER BY priority DESC, created_at DESC",
    )?;
    let rows = stmt
        .query_map([], |row| {
            let children_json: Option<String> = row.get(10)?;
            let selected_children_json: Option<String> = row.get(15)?;
            let expected_hash_json: Option<String> = row.get(16)?;
            let network_route_json: Option<String> = row.get(30).ok().flatten();

            Ok(Download {
                id: row.get(0)?,
                url: row.get(1)?,
                provider: row.get(2)?,
                identity_key: row.get(3)?,
                filename: row.get(4)?,
                dest_path: row.get(5)?,
                size: row.get::<_, i64>(6)? as u64,
                duration_secs: row.get::<_, Option<i64>>(32)?.map(|value| value as u64),
                bytes_downloaded: row.get::<_, i64>(7)? as u64,
                status: parse_status(&row.get::<_, String>(8)?),
                is_folder: row.get::<_, i64>(9)? != 0,
                children: children_json
                    .as_deref()
                    .and_then(|raw| serde_json::from_str::<Option<Vec<FileChildInfo>>>(raw).ok())
                    .flatten(),
                retry_count: row.get::<_, i64>(11)? as u32,
                max_retries: row.get::<_, i64>(12)? as u32,
                speed_limit_kib: row.get::<_, i64>(13)? as u64,
                parallel_parts: row.get::<_, i64>(14)? as u32,
                selected_children: selected_children_json
                    .as_deref()
                    .and_then(|raw| serde_json::from_str::<Option<Vec<String>>>(raw).ok())
                    .flatten(),
                expected_hash: expected_hash_json
                    .as_deref()
                    .and_then(|raw| serde_json::from_str::<Option<crate::models::ExpectedHash>>(raw).ok())
                    .flatten(),
                retry_at: row.get::<_, Option<i64>>(17)?.map(|value| value as u64),
                captcha_type: row.get(18)?,
                captcha_sitekey: row.get(19)?,
                captcha_page_url: row.get(20)?,
                captcha_token: row.get(21)?,
                error: row.get(22)?,
                error_kind: row.get(37).ok().flatten(),
                priority: row.get::<_, i64>(23)? as i32,
                created_at: row.get::<_, i64>(24)? as u64,
                started_at: row.get::<_, Option<i64>>(25)?.map(|value| value as u64),
                completed_at: row.get::<_, Option<i64>>(26)?.map(|value| value as u64),
                last_progress_at: row.get::<_, Option<i64>>(27)?.map(|value| value as u64),
                pinned: row.get::<_, i64>(28)? != 0,
                package_id: row.get(29).ok().flatten(),
                network_route: network_route_json
                    .as_deref()
                    .and_then(|raw| serde_json::from_str::<Option<crate::models::DownloadNetworkRoute>>(raw).ok())
                    .flatten(),
                request_headers: None,
                speed_bps: 0,
                eta_secs: 0,
                thumbnail_url: row.get(33).ok().flatten(),
                thumbnail_data: row.get(34).ok().flatten(),
                channel_name: row.get(35).ok().flatten(),
                channel_thumbnail_url: row.get(36).ok().flatten(),
                auto_tor_on_limit: row.get::<_, i64>(31)? != 0,
                tor_required: row.get::<_, i64>(38).unwrap_or(0) != 0,
            })
        })?
        .filter_map(|row| row.ok())
        .collect();
    Ok(rows)
}

pub fn load_public_settings(conn: &Connection) -> Result<PublicSettings> {
    let raw = conn
        .query_row(
            "SELECT value FROM app_kv WHERE key = 'public_settings'",
            [],
            |row| row.get::<_, String>(0),
        )
        .optional()?;

    Ok(raw
        .as_deref()
        .map(serde_json::from_str::<PublicSettings>)
        .transpose()?
        .unwrap_or_default())
}

pub fn load_legacy_config_migrations(conn: &Connection) -> Result<Vec<LegacyConfigMigration>> {
    let raw = conn
        .query_row(
            "SELECT value FROM app_kv WHERE key = 'legacy_config_migrations'",
            [],
            |row| row.get::<_, String>(0),
        )
        .optional()?;

    Ok(raw
        .as_deref()
        .map(serde_json::from_str::<Vec<LegacyConfigMigration>>)
        .transpose()?
        .unwrap_or_default())
}

pub fn mark_legacy_config_migration(conn: &Connection, version: i64, name: &str) -> Result<()> {
    let mut current = load_legacy_config_migrations(conn)?;
    if current.iter().any(|item| item.version == version) {
        return Ok(());
    }

    current.push(LegacyConfigMigration {
        version,
        name: name.to_string(),
        applied_at: now_secs() as u64,
    });
    current.sort_by(|left, right| left.version.cmp(&right.version));

    conn.execute(
        "INSERT INTO app_kv (key, value, updated_at)
         VALUES ('legacy_config_migrations', ?1, ?2)
         ON CONFLICT(key) DO UPDATE SET
             value = excluded.value,
             updated_at = excluded.updated_at",
        params![serde_json::to_string(&current)?, now_secs()],
    )?;
    Ok(())
}

pub fn save_public_settings(conn: &Connection, settings: &PublicSettings) -> Result<()> {
    let payload = serde_json::to_string(settings)?;
    conn.execute(
        "INSERT INTO app_kv (key, value, updated_at)
         VALUES ('public_settings', ?1, ?2)
         ON CONFLICT(key) DO UPDATE SET
             value = excluded.value,
             updated_at = excluded.updated_at",
        params![payload, now_secs()],
    )?;
    Ok(())
}

pub fn load_secure_settings(conn: &Connection) -> Result<SecureSettings> {
    let raw = conn
        .query_row(
            "SELECT value FROM app_kv WHERE key = 'secure_settings'",
            [],
            |row| row.get::<_, String>(0),
        )
        .optional()?;

    Ok(raw
        .as_deref()
        .map(serde_json::from_str::<SecureSettings>)
        .transpose()?
        .unwrap_or_default())
}

pub fn load_secure_settings_from_path(db_path: &str) -> Result<SecureSettings> {
    let conn = Connection::open(db_path)?;
    load_secure_settings(&conn)
}

pub fn save_secure_settings(conn: &Connection, settings: &SecureSettings) -> Result<()> {
    let payload = serde_json::to_string(settings)?;
    conn.execute(
        "INSERT INTO app_kv (key, value, updated_at)
         VALUES ('secure_settings', ?1, ?2)
         ON CONFLICT(key) DO UPDATE SET
             value = excluded.value,
             updated_at = excluded.updated_at",
        params![payload, now_secs()],
    )?;
    Ok(())
}

pub fn load_history(conn: &Connection) -> Result<Vec<HistoryItem>> {
    search_history(conn, &HistorySearch {
        page: 0,
        page_size: 500,
        ..HistorySearch::default()
    })
}

#[derive(Debug, Default, Clone)]
pub struct HistorySearch {
    pub q: Option<String>,
    pub host: Option<String>,
    pub from: Option<String>,
    pub to: Option<String>,
    pub page: usize,
    pub page_size: usize,
}

pub fn search_history(conn: &Connection, filters: &HistorySearch) -> Result<Vec<HistoryItem>> {
    let mut sql = String::from(
        "SELECT h.id, h.url, h.title, h.host, h.thumbnail, h.date, h.format_id, h.output_path, h.sha256_hash
         FROM download_history h",
    );
    let mut where_parts = Vec::new();
    let mut values = Vec::<Value>::new();

    if let Some(query) = filters.q.as_deref().and_then(fts_match_query) {
        sql.push_str(" JOIN history_fts ON history_fts.rowid = h.rowid");
        where_parts.push("history_fts MATCH ?".to_string());
        values.push(Value::Text(query));
    }

    if let Some(host) = filters.host.as_deref().map(str::trim).filter(|host| !host.is_empty()) {
        where_parts.push("h.host = ?".to_string());
        values.push(Value::Text(host.to_lowercase()));
    }

    if let Some(from) = filters.from.as_deref().map(str::trim).filter(|from| !from.is_empty()) {
        where_parts.push("h.date >= ?".to_string());
        values.push(Value::Text(from.to_string()));
    }

    if let Some(to) = filters.to.as_deref().map(str::trim).filter(|to| !to.is_empty()) {
        where_parts.push("h.date <= ?".to_string());
        let end_of_day = if to.len() == 10 {
            format!("{to}T23:59:59.999Z")
        } else {
            to.to_string()
        };
        values.push(Value::Text(end_of_day));
    }

    if !where_parts.is_empty() {
        sql.push_str(" WHERE ");
        sql.push_str(&where_parts.join(" AND "));
    }

    let page_size = filters.page_size.clamp(1, 200);
    let offset = filters.page.saturating_mul(page_size);
    sql.push_str(" ORDER BY h.date DESC, h.updated_at DESC LIMIT ? OFFSET ?");
    values.push(Value::Integer(page_size as i64));
    values.push(Value::Integer(offset as i64));

    let mut stmt = conn.prepare(
        &sql,
    )?;
    let rows = stmt
        .query_map(params_from_iter(values), |row| {
            Ok(HistoryItem {
                id: row.get(0)?,
                url: row.get(1)?,
                title: row.get(2)?,
                host: row.get(3)?,
                thumbnail: row.get(4)?,
                date: row.get(5)?,
                format_id: row.get(6)?,
                output_path: row.get(7)?,
                sha256_hash: row.get(8)?,
            })
        })?
        .filter_map(|row| row.ok())
        .collect();
    Ok(rows)
}

/// Dado um conjunto de URLs, retorna as que já existem no histórico de concluídos,
/// mapeando url -> título. Usado pelo capturador para marcar "já baixado".
pub fn find_history_titles_by_urls(
    conn: &Connection,
    urls: &[String],
) -> Result<std::collections::HashMap<String, String>> {
    let mut found = std::collections::HashMap::new();
    if urls.is_empty() {
        return Ok(found);
    }
    let placeholders = urls.iter().map(|_| "?").collect::<Vec<_>>().join(",");
    let sql = format!(
        "SELECT url, title FROM download_history WHERE url IN ({placeholders})"
    );
    let mut stmt = conn.prepare(&sql)?;
    let rows = stmt.query_map(rusqlite::params_from_iter(urls.iter()), |row| {
        Ok((row.get::<_, String>(0)?, row.get::<_, String>(1)?))
    })?;
    for row in rows {
        let (url, title) = row?;
        found.insert(url, title);
    }
    Ok(found)
}

pub fn list_history_hosts(conn: &Connection) -> Result<Vec<String>> {
    let mut stmt = conn.prepare(
        "SELECT DISTINCT host
         FROM download_history
         WHERE host != ''
         ORDER BY host ASC",
    )?;
    let rows = stmt
        .query_map([], |row| row.get::<_, String>(0))?
        .filter_map(|row| row.ok())
        .collect();
    Ok(rows)
}

pub fn replace_history(conn: &Connection, items: &[HistoryItem]) -> Result<()> {
    let tx = conn.unchecked_transaction()?;
    tx.execute("DELETE FROM download_history", [])?;

    {
        let mut stmt = tx.prepare(
            "INSERT INTO download_history
                 (id, url, title, host, thumbnail, date, format_id, output_path, sha256_hash, updated_at)
             VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)",
        )?;

        for item in items {
            let host = if item.host.trim().is_empty() {
                history_host(&item.url)
            } else {
                item.host.clone()
            };
            stmt.execute(params![
                item.id,
                item.url,
                item.title,
                host,
                item.thumbnail,
                item.date,
                item.format_id,
                item.output_path,
                item.sha256_hash,
                now_secs(),
            ])?;
        }
    }

    tx.commit()?;
    Ok(())
}

pub fn upsert_history_item(conn: &Connection, item: &HistoryItem) -> Result<()> {
    let host = if item.host.trim().is_empty() {
        history_host(&item.url)
    } else {
        item.host.clone()
    };
    conn.execute(
        "INSERT INTO download_history
             (id, url, title, host, thumbnail, date, format_id, output_path, sha256_hash, updated_at)
         VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)
         ON CONFLICT(id) DO UPDATE SET
             url = excluded.url,
             title = excluded.title,
             host = excluded.host,
             thumbnail = excluded.thumbnail,
             date = excluded.date,
             format_id = excluded.format_id,
             output_path = excluded.output_path,
             sha256_hash = excluded.sha256_hash,
             updated_at = excluded.updated_at",
        params![
            item.id,
            item.url,
            item.title,
            host,
            item.thumbnail,
            item.date,
            item.format_id,
            item.output_path,
            item.sha256_hash,
            now_secs(),
        ],
    )?;
    Ok(())
}

pub fn delete_history_item(conn: &Connection, id: &str) -> Result<()> {
    conn.execute("DELETE FROM download_history WHERE id = ?1", params![id])?;
    Ok(())
}

pub fn clear_history(conn: &Connection) -> Result<()> {
    conn.execute("DELETE FROM download_history", [])?;
    Ok(())
}

pub fn insert_intercept_history(conn: &Connection, item: &crate::models::InterceptHistoryItem) -> Result<()> {
    conn.execute(
        "INSERT INTO intercept_history (id, url, filename, mime_type, size, status, created_at)
         VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7)",
        params![
            item.id,
            item.url,
            item.filename,
            item.mime_type,
            item.size as i64,
            item.status,
            item.created_at as i64,
        ],
    )?;
    Ok(())
}

pub fn list_intercept_history(conn: &Connection, limit: usize) -> Result<Vec<crate::models::InterceptHistoryItem>> {
    let mut stmt = conn.prepare(
        "SELECT id, url, filename, mime_type, size, status, created_at
         FROM intercept_history
         ORDER BY created_at DESC
         LIMIT ?1",
    )?;
    let rows = stmt
        .query_map(params![limit.min(200) as i64], |row| {
            Ok(crate::models::InterceptHistoryItem {
                id: row.get(0)?,
                url: row.get(1)?,
                filename: row.get(2)?,
                mime_type: row.get(3)?,
                size: row.get::<_, i64>(4)? as u64,
                status: row.get(5)?,
                created_at: row.get::<_, i64>(6)? as u64,
            })
        })?
        .filter_map(|row| row.ok())
        .collect();
    Ok(rows)
}

pub fn find_completed_duplicate_by_identity(
    conn: &Connection,
    identity_key: &str,
) -> Result<Option<DuplicateDownload>> {
    Ok(conn.query_row(
        "SELECT id, filename, url, provider, dest_path, status, completed_at, identity_key, expected_hash_json
         FROM downloads
         WHERE identity_key = ?1 AND status = 'complete'
         ORDER BY completed_at DESC, created_at DESC
         LIMIT 1",
        params![identity_key],
        duplicate_download_from_row,
    )
    .optional()?)
}

pub fn find_history_duplicate_by_sha256(
    conn: &Connection,
    sha256_hash: &str,
) -> Result<Option<DuplicateDownload>> {
    Ok(conn.query_row(
        "SELECT id, title, url, output_path, date, sha256_hash
         FROM download_history
         WHERE sha256_hash = ?1 AND sha256_hash IS NOT NULL AND sha256_hash != ''
         ORDER BY date DESC, updated_at DESC
         LIMIT 1",
        params![sha256_hash],
        |row| {
            Ok(DuplicateDownload {
                id: row.get(0)?,
                filename: row.get(1)?,
                url: row.get(2)?,
                provider: "history".to_string(),
                path: row.get::<_, Option<String>>(3)?.unwrap_or_default(),
                status: DownloadStatus::Complete,
                completed_at: None,
                identity_key: None,
                sha256_hash: row.get(5)?,
            })
        },
    )
    .optional()?)
}

pub fn load_duplicate_groups(conn: &Connection) -> Result<Vec<DuplicateGroup>> {
    let mut groups = Vec::new();

    let mut stmt = conn.prepare(
        "SELECT identity_key
         FROM downloads
         WHERE identity_key != ''
         GROUP BY identity_key
         HAVING COUNT(*) > 1",
    )?;
    let keys = stmt
        .query_map([], |row| row.get::<_, String>(0))?
        .filter_map(|row| row.ok())
        .collect::<Vec<_>>();

    for key in keys {
        let mut items_stmt = conn.prepare(
            "SELECT id, filename, url, provider, dest_path, status, completed_at, identity_key, expected_hash_json
             FROM downloads
             WHERE identity_key = ?1
             ORDER BY completed_at DESC, created_at DESC",
        )?;
        let items = items_stmt
            .query_map(params![key], duplicate_download_from_row)?
            .filter_map(|row| row.ok())
            .collect::<Vec<_>>();
        if items.len() > 1 {
            groups.push(DuplicateGroup {
                kind: "identity_key".to_string(),
                key,
                items,
            });
        }
    }

    let mut history_stmt = conn.prepare(
        "SELECT sha256_hash
         FROM download_history
         WHERE sha256_hash IS NOT NULL AND sha256_hash != ''
         GROUP BY sha256_hash
         HAVING COUNT(*) > 1",
    )?;
    let hash_keys = history_stmt
        .query_map([], |row| row.get::<_, String>(0))?
        .filter_map(|row| row.ok())
        .collect::<Vec<_>>();

    for key in hash_keys {
        let mut items_stmt = conn.prepare(
            "SELECT id, title, url, output_path, date, sha256_hash
             FROM download_history
             WHERE sha256_hash = ?1
             ORDER BY date DESC, updated_at DESC",
        )?;
        let items = items_stmt
            .query_map(params![key], |row| {
                Ok(DuplicateDownload {
                    id: row.get(0)?,
                    filename: row.get(1)?,
                    url: row.get(2)?,
                    provider: "history".to_string(),
                    path: row.get::<_, Option<String>>(3)?.unwrap_or_default(),
                    status: DownloadStatus::Complete,
                    completed_at: None,
                    identity_key: None,
                    sha256_hash: row.get(5)?,
                })
            })?
            .filter_map(|row| row.ok())
            .collect::<Vec<_>>();
        if items.len() > 1 {
            groups.push(DuplicateGroup {
                kind: "sha256".to_string(),
                key,
                items,
            });
        }
    }

    Ok(groups)
}

fn duplicate_download_from_row(row: &rusqlite::Row<'_>) -> rusqlite::Result<DuplicateDownload> {
    let expected_hash_json: Option<String> = row.get(8)?;
    let sha256_hash = expected_hash_json
        .as_deref()
        .and_then(|raw| serde_json::from_str::<Option<crate::models::ExpectedHash>>(raw).ok())
        .flatten()
        .and_then(|hash| {
            if matches!(hash.algorithm, crate::models::HashAlgorithm::Sha256) {
                Some(hash.value)
            } else {
                None
            }
        });

    Ok(DuplicateDownload {
        id: row.get(0)?,
        filename: row.get(1)?,
        url: row.get(2)?,
        provider: row.get(3)?,
        path: row.get(4)?,
        status: parse_status(&row.get::<_, String>(5)?),
        completed_at: row.get::<_, Option<i64>>(6)?.map(|value| value as u64),
        identity_key: row.get(7)?,
        sha256_hash,
    })
}

#[derive(Debug, Clone)]
pub struct DirectHttpPartState {
    pub part_index: usize,
    pub bytes_downloaded: u64,
}

pub fn load_direct_http_parts(
    conn: &Connection,
    download_key: &str,
    etag: Option<&str>,
    last_modified: Option<&str>,
) -> Result<Vec<DirectHttpPartState>> {
    let mut stmt = conn.prepare(
        "SELECT part_index, bytes_downloaded, etag, last_modified
         FROM direct_http_parts
         WHERE download_key = ?1
         ORDER BY part_index ASC",
    )?;
    let rows = stmt
        .query_map(params![download_key], |row| {
            Ok((
                row.get::<_, i64>(0)?,
                row.get::<_, i64>(1)?,
                row.get::<_, Option<String>>(2)?,
                row.get::<_, Option<String>>(3)?,
            ))
        })?
        .filter_map(|row| row.ok())
        .collect::<Vec<_>>();

    if rows.iter().any(|(_, _, stored_etag, stored_last_modified)| {
        stored_etag.as_deref() != etag || stored_last_modified.as_deref() != last_modified
    }) {
        clear_direct_http_parts(conn, download_key)?;
        return Ok(Vec::new());
    }

    Ok(rows
        .into_iter()
        .filter_map(|(part_index, bytes_downloaded, _, _)| {
            Some(DirectHttpPartState {
                part_index: usize::try_from(part_index).ok()?,
                bytes_downloaded: u64::try_from(bytes_downloaded).ok()?,
            })
        })
        .collect())
}

pub fn save_direct_http_part(
    conn: &Connection,
    download_key: &str,
    part_index: usize,
    url: &str,
    etag: Option<&str>,
    last_modified: Option<&str>,
    start_byte: u64,
    end_byte: u64,
    bytes_downloaded: u64,
) -> Result<()> {
    conn.execute(
        "INSERT INTO direct_http_parts
             (download_key, part_index, url, etag, last_modified, start_byte,
              end_byte, bytes_downloaded, updated_at)
         VALUES (?1,?2,?3,?4,?5,?6,?7,?8,?9)
         ON CONFLICT(download_key, part_index) DO UPDATE SET
             url              = excluded.url,
             etag             = excluded.etag,
             last_modified    = excluded.last_modified,
             start_byte       = excluded.start_byte,
             end_byte         = excluded.end_byte,
             bytes_downloaded = excluded.bytes_downloaded,
             updated_at       = excluded.updated_at",
        params![
            download_key,
            part_index as i64,
            url,
            etag,
            last_modified,
            start_byte as i64,
            end_byte as i64,
            bytes_downloaded as i64,
            now_secs(),
        ],
    )?;
    Ok(())
}

pub fn clear_direct_http_parts(conn: &Connection, download_key: &str) -> Result<()> {
    conn.execute(
        "DELETE FROM direct_http_parts WHERE download_key = ?1",
        params![download_key],
    )?;
    Ok(())
}

/// Remove as linhas de resume do Direct HTTP de um download pelo `dest_path`,
/// independente de como a URL foi normalizada na chave (`{url}\n{dest_path}`).
/// Usado ao excluir um download para não deixar estado de resume órfão.
pub fn clear_direct_http_parts_for_dest(conn: &Connection, dest_path: &str) -> Result<()> {
    conn.execute(
        "DELETE FROM direct_http_parts WHERE download_key LIKE '%' || char(10) || ?1",
        params![dest_path],
    )?;
    Ok(())
}

/// Reaponta as linhas de resume do Direct HTTP quando o arquivo é movido de pasta.
/// A chave é `{url}\n{dest_path}`; trocamos o sufixo do dest_path para que o resume
/// continue funcionando após "Mover para..." (item 6).
pub fn remap_direct_http_dest(conn: &Connection, old_dest: &str, new_dest: &str) -> Result<()> {
    conn.execute(
        "UPDATE direct_http_parts
             SET download_key = REPLACE(download_key, char(10) || ?1, char(10) || ?2)
         WHERE download_key LIKE '%' || char(10) || ?1",
        params![old_dest, new_dest],
    )?;
    Ok(())
}

pub fn load_cached_file_info(conn: &Connection, url: &str) -> Result<Option<CachedFileInfo>> {
    conn.query_row(
        "SELECT url, provider_id, name, size, mime_type, is_folder, children_json, thumbnail_url, channel_name, channel_thumbnail_url, cached_at, last_checked_at, duration_secs
         FROM file_info_cache
         WHERE url = ?1",
        params![url],
        |row| {
            let children_json: Option<String> = row.get(6)?;
            Ok(CachedFileInfo {
                url: row.get(0)?,
                provider_id: row.get(1)?,
                name: row.get(2)?,
                size: row.get::<_, i64>(3)? as u64,
                duration_secs: row.get::<_, Option<i64>>(12)?.map(|value| value as u64),
                mime_type: row.get(4)?,
                is_folder: row.get::<_, i64>(5)? != 0,
                children: children_json
                    .as_deref()
                    .and_then(|raw| serde_json::from_str::<Option<Vec<FileChildInfo>>>(raw).ok())
                    .flatten(),
                thumbnail_url: row.get(7)?,
                channel_name: row.get(8)?,
                channel_thumbnail_url: row.get(9)?,
                cached_at: row.get::<_, i64>(10)? as u64,
                last_checked_at: row.get::<_, Option<i64>>(11)?.map(|value| value as u64),
            })
        },
    )
    .optional()
    .map_err(Into::into)
}

pub fn file_info_cache_stats(conn: &Connection) -> Result<(u64, u64)> {
    let (count, bytes): (i64, Option<i64>) = conn.query_row(
        "SELECT COUNT(*), COALESCE(SUM(LENGTH(url) + LENGTH(provider_id) + LENGTH(name) + COALESCE(LENGTH(mime_type), 0) + COALESCE(LENGTH(children_json), 0)), 0)
         FROM file_info_cache",
        [],
        |row| Ok((row.get(0)?, row.get(1)?)),
    )?;
    Ok((count.max(0) as u64, bytes.unwrap_or(0).max(0) as u64))
}

pub fn clear_file_info_cache(conn: &Connection) -> Result<u64> {
    let removed = conn.execute("DELETE FROM file_info_cache", [])?;
    Ok(removed as u64)
}

/// Devolve o URL final ainda válido de um host, se ele já foi resolvido nesta
/// instalação. O cache é deliberadamente separado do cache de metadados: o
/// valor é um token de download temporário e nunca deve ser exposto à UI.
pub fn load_resolved_download_link(
    conn: &Connection,
    provider_id: &str,
    source_url: &str,
) -> Result<Option<String>> {
    let now = now_secs();
    // Higiene best-effort: links vencidos não têm mais utilidade e podem conter
    // tokens assinados que não devem permanecer no banco.
    let _ = conn.execute(
        "DELETE FROM resolved_download_link_cache WHERE expires_at <= ?1",
        params![now],
    );

    conn.query_row(
        "SELECT direct_url
         FROM resolved_download_link_cache
         WHERE provider_id = ?1 AND source_url = ?2 AND expires_at > ?3",
        params![provider_id, source_url, now],
        |row| row.get(0),
    )
    .optional()
    .map_err(Into::into)
}

pub fn save_resolved_download_link(
    conn: &Connection,
    provider_id: &str,
    source_url: &str,
    direct_url: &str,
    referer_url: Option<&str>,
    expires_at: u64,
) -> Result<()> {
    let now = now_secs();
    conn.execute(
        "INSERT INTO resolved_download_link_cache
             (provider_id, source_url, direct_url, referer_url, created_at, expires_at, last_used_at)
         VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?5)
         ON CONFLICT(provider_id, source_url) DO UPDATE SET
             direct_url = excluded.direct_url,
             referer_url = excluded.referer_url,
             created_at = excluded.created_at,
             expires_at = excluded.expires_at,
             last_used_at = excluded.last_used_at",
        params![
            provider_id,
            source_url,
            direct_url,
            referer_url,
            now,
            expires_at as i64,
        ],
    )?;
    Ok(())
}

pub fn touch_resolved_download_link(
    conn: &Connection,
    provider_id: &str,
    source_url: &str,
) -> Result<()> {
    conn.execute(
        "UPDATE resolved_download_link_cache
         SET last_used_at = ?3
         WHERE provider_id = ?1 AND source_url = ?2",
        params![provider_id, source_url, now_secs()],
    )?;
    Ok(())
}

pub fn delete_resolved_download_link(
    conn: &Connection,
    provider_id: &str,
    source_url: &str,
) -> Result<()> {
    conn.execute(
        "DELETE FROM resolved_download_link_cache
         WHERE provider_id = ?1 AND source_url = ?2",
        params![provider_id, source_url],
    )?;
    Ok(())
}

#[allow(clippy::too_many_arguments)]
pub fn save_cached_file_info(
    conn: &Connection,
    url: &str,
    provider_id: &str,
    name: &str,
    size: u64,
    duration_secs: Option<u64>,
    mime_type: Option<&str>,
    is_folder: bool,
    children: &Option<Vec<FileChildInfo>>,
    thumbnail_url: Option<&str>,
    channel_name: Option<&str>,
    channel_thumbnail_url: Option<&str>,
) -> Result<()> {
    let now = now_secs();
    conn.execute(
        "INSERT INTO file_info_cache
             (url, provider_id, name, size, mime_type, is_folder, children_json, thumbnail_url, channel_name, channel_thumbnail_url, cached_at, last_checked_at, duration_secs)
         VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?11, ?12)
         ON CONFLICT(url) DO UPDATE SET
             provider_id = excluded.provider_id,
             name = excluded.name,
             size = excluded.size,
             mime_type = excluded.mime_type,
             is_folder = excluded.is_folder,
             children_json = excluded.children_json,
             thumbnail_url = excluded.thumbnail_url,
             channel_name = excluded.channel_name,
             channel_thumbnail_url = excluded.channel_thumbnail_url,
             duration_secs = excluded.duration_secs,
             cached_at = excluded.cached_at,
             last_checked_at = excluded.last_checked_at",
        params![
            url,
            provider_id,
            name,
            size as i64,
            mime_type,
            if is_folder { 1 } else { 0 },
            to_json(children),
            thumbnail_url,
            channel_name,
            channel_thumbnail_url,
            now,
            duration_secs.map(|value| value as i64),
        ],
    )?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::models::{Download, DownloadStatus, FileChildInfo};

    fn temp_db_path(name: &str) -> std::path::PathBuf {
        std::env::temp_dir().join(format!("gdownloader-db-test-{name}-{}.sqlite", uuid::Uuid::new_v4()))
    }

    fn sample_download(status: DownloadStatus) -> Download {
        Download {
            id: "download-1".to_string(),
            url: "https://example.com/file".to_string(),
            provider: "Example".to_string(),
            identity_key: "example::https://example.com/file".to_string(),
            filename: "file.bin".to_string(),
            size: 1234,
            dest_path: "/tmp/file.bin".to_string(),
            status,
            bytes_downloaded: 120,
            speed_bps: 0,
            eta_secs: 0,
            duration_secs: None,
            is_folder: true,
            children: Some(vec![FileChildInfo {
                filename: "child.bin".to_string(),
                size: 120,
                mime_type: Some("application/octet-stream".to_string()),
                is_folder: false,
                path: Some("/child.bin".to_string()),
                source_url: Some("https://example.com/child".to_string()),
                bytes_downloaded: Some(12),
                speed_bps: Some(0),
                eta_secs: Some(0),
                status: Some(DownloadStatus::WaitingCaptcha),
            }]),
            retry_count: 1,
            max_retries: 3,
            speed_limit_kib: 256,
            parallel_parts: 2,
            selected_children: Some(vec!["https://example.com/child".to_string()]),
            expected_hash: None,
            retry_at: Some(999),
            captcha_type: Some("recaptcha2".to_string()),
            captcha_sitekey: Some("sitekey".to_string()),
            captcha_page_url: Some("https://example.com/captcha".to_string()),
            captcha_token: Some("token".to_string()),
            error: Some("erro".to_string()),
            error_kind: None,
            priority: 5,
            created_at: 111,
            started_at: Some(222),
            completed_at: None,
            last_progress_at: Some(333),
            pinned: false,
            package_id: None,
            request_headers: None,
            network_route: None,
            thumbnail_url: None,
            thumbnail_data: None,
            channel_name: None,
            channel_thumbnail_url: None,
            auto_tor_on_limit: false,
            tor_required: false,
        }
    }

    #[test]
    fn migrations_create_expected_schema_and_indexes() {
        let path = temp_db_path("migrations");
        let conn = init(path.to_string_lossy().as_ref()).unwrap();

        assert!(column_exists(&conn, "downloads", "identity_key").unwrap());
        assert!(column_exists(&conn, "downloads", "priority").unwrap());
        assert!(column_exists(&conn, "downloads", "started_at").unwrap());
        assert!(column_exists(&conn, "downloads", "completed_at").unwrap());
        assert!(column_exists(&conn, "downloads", "last_progress_at").unwrap());
        assert!(column_exists(&conn, "downloads", "error_kind").unwrap());

        let index_count: i64 = conn
            .query_row(
                "SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_downloads_status_created_at'",
                [],
                |row| row.get(0),
            )
            .unwrap();
        assert_eq!(index_count, 1);

        std::fs::remove_file(path).ok();
    }

    #[test]
    fn persists_resolved_download_link_until_expiry_or_invalidation() {
        let path = temp_db_path("resolved-link");
        let conn = init(path.to_string_lossy().as_ref()).unwrap();
        let source = "https://1fichier.com/?example";
        let direct = "https://download.1fichier.com/token";

        save_resolved_download_link(
            &conn,
            "1fichier",
            source,
            direct,
            Some(source),
            (now_secs() as u64).saturating_add(3_600),
        )
        .unwrap();
        assert_eq!(
            load_resolved_download_link(&conn, "1fichier", source).unwrap().as_deref(),
            Some(direct),
        );

        touch_resolved_download_link(&conn, "1fichier", source).unwrap();
        delete_resolved_download_link(&conn, "1fichier", source).unwrap();
        assert!(load_resolved_download_link(&conn, "1fichier", source).unwrap().is_none());

        std::fs::remove_file(path).ok();
    }

    #[test]
    fn reensure_columns_fixes_legacy_db_missing_expected_hash() {
        // Simula um DB antigo: v2 já aplicada (marcada em schema_migrations) sem a
        // coluna expected_hash_json, que só foi pendurada na lista da v2 depois.
        let path = temp_db_path("legacy-columns");
        {
            // Marca só a v2 como aplicada. Assim, ao inicializar, a v1 cria a tabela
            // `downloads` (sem expected_hash_json), a v2 é pulada (como num DB antigo
            // que rodou a v2 antes da coluna existir) e o resto roda normalmente.
            let conn = Connection::open(&path).unwrap();
            conn.execute_batch(
                "CREATE TABLE schema_migrations (
                     version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL);",
            )
            .unwrap();
            conn.execute(
                "INSERT INTO schema_migrations (version, name, applied_at) VALUES (2, 'legacy-v2', 0)",
                [],
            )
            .unwrap();
        }

        // init() deve rodar a v18 e reparar as colunas ausentes.
        let conn = init(path.to_string_lossy().as_ref()).unwrap();
        assert!(column_exists(&conn, "downloads", "expected_hash_json").unwrap());
        assert!(column_exists(&conn, "downloads", "captcha_token").unwrap());

        std::fs::remove_file(path).ok();
    }

    #[test]
    fn persists_complex_download_states_and_clears_terminal_entries() {
        let path = temp_db_path("persistence");
        let conn = init(path.to_string_lossy().as_ref()).unwrap();

        let waiting = sample_download(DownloadStatus::WaitingCaptcha);
        upsert(&conn, &waiting).unwrap();

        let mut rate_limited = sample_download(DownloadStatus::RateLimited);
        rate_limited.id = "download-2".to_string();
        rate_limited.identity_key = "example::https://example.com/file-2".to_string();
        rate_limited.retry_at = Some(4444);
        rate_limited.error_kind = Some("rate_limit_server".to_string());
        upsert(&conn, &rate_limited).unwrap();

        let mut complete = sample_download(DownloadStatus::Complete);
        complete.id = "download-3".to_string();
        complete.identity_key = "example::https://example.com/file-3".to_string();
        complete.completed_at = Some(5555);
        upsert(&conn, &complete).unwrap();

        let loaded = load_all_downloads(&conn).unwrap();
        assert_eq!(loaded.len(), 3);
        assert!(loaded.iter().any(|item| item.status == DownloadStatus::WaitingCaptcha && item.children.as_ref().is_some_and(|children| !children.is_empty())));
        assert!(loaded.iter().any(|item| {
            item.status == DownloadStatus::RateLimited
                && item.retry_at == Some(4444)
                && item.error_kind.as_deref() == Some("rate_limit_server")
        }));
        assert!(loaded.iter().any(|item| item.status == DownloadStatus::Complete && item.completed_at == Some(5555)));

        delete_finished(&conn).unwrap();
        let loaded_after_clear = load_all_downloads(&conn).unwrap();
        assert_eq!(loaded_after_clear.len(), 2);
        assert!(loaded_after_clear.iter().all(|item| item.status != DownloadStatus::Complete));

        std::fs::remove_file(path).ok();
    }

    #[test]
    fn clear_finished_preserves_partial_and_persists_auto_tor() {
        let path = temp_db_path("clear-finished-partial");
        let conn = init(path.to_string_lossy().as_ref()).unwrap();

        // Erro NA METADE (bytes 120 de 1234) — deve sobreviver à limpeza.
        let mut half_errored = sample_download(DownloadStatus::Error);
        half_errored.id = "half".to_string();
        half_errored.identity_key = "example::half".to_string();
        half_errored.auto_tor_on_limit = true; // confirma persistência do novo campo
        upsert(&conn, &half_errored).unwrap();

        // Erro SEM nada baixado — deve ser limpo.
        let mut empty_errored = sample_download(DownloadStatus::Error);
        empty_errored.id = "empty".to_string();
        empty_errored.identity_key = "example::empty".to_string();
        empty_errored.bytes_downloaded = 0;
        upsert(&conn, &empty_errored).unwrap();

        // Concluído — deve ser limpo.
        let mut complete = sample_download(DownloadStatus::Complete);
        complete.id = "done".to_string();
        complete.identity_key = "example::done".to_string();
        upsert(&conn, &complete).unwrap();

        delete_finished(&conn).unwrap();
        let remaining = load_all_downloads(&conn).unwrap();
        assert_eq!(remaining.len(), 1);
        let survivor = &remaining[0];
        assert_eq!(survivor.id, "half");
        assert!(survivor.auto_tor_on_limit, "flag auto_tor_on_limit deve persistir");

        std::fs::remove_file(path).ok();
    }

    #[test]
    fn package_id_escrito_fora_da_memoria_volta_no_apply_e_no_json() {
        let path = temp_db_path("package-id-sync");
        let conn = init(path.to_string_lossy().as_ref()).unwrap();

        let mut download = sample_download(DownloadStatus::Downloading);
        download.id = "dl-grupo".to_string();
        download.package_id = None;
        upsert(&conn, &download).unwrap();

        // Simula o assign do sidecar Go: UPDATE direto, memória do Rust intacta.
        conn.execute(
            "UPDATE downloads SET package_id = ?1 WHERE id = ?2",
            params!["pkg-1", "dl-grupo"],
        )
        .unwrap();

        // O upsert de progresso não pode apagar a coluna (é o que mantém o
        // grupo no banco enquanto a memória ainda está velha).
        download.bytes_downloaded = 400;
        upsert(&conn, &download).unwrap();
        let still_there: Option<String> = conn
            .query_row(
                "SELECT package_id FROM downloads WHERE id = ?1",
                params!["dl-grupo"],
                |row| row.get(0),
            )
            .unwrap();
        assert_eq!(still_there.as_deref(), Some("pkg-1"));

        let mut memory = HashMap::new();
        memory.insert(download.id.clone(), download);
        assert!(memory.get("dl-grupo").unwrap().package_id.is_none());

        let from_db = load_package_ids(&conn).unwrap();
        apply_package_ids(&mut memory, &from_db);
        let synced = memory.get("dl-grupo").unwrap();
        assert_eq!(synced.package_id.as_deref(), Some("pkg-1"));

        let json = serde_json::to_value(synced).unwrap();
        assert_eq!(json["package_id"], "pkg-1");

        let event = serde_json::to_value(crate::models::WsEvent::Progress {
            id: "dl-grupo".to_string(),
            bytes: 400,
            total: 1234,
            speed: 10,
            eta: 80,
            status: DownloadStatus::Downloading,
            child_path: None,
            child_filename: None,
            child_bytes: None,
            child_total: None,
            child_speed: None,
            child_eta: None,
            package_id: Some("pkg-1".to_string()),
        })
        .unwrap();
        assert_eq!(event["type"], "progress");
        assert_eq!(event["package_id"], "pkg-1");

        let without_group = serde_json::to_value(crate::models::WsEvent::Progress {
            id: "dl-grupo".to_string(),
            bytes: 400,
            total: 1234,
            speed: 10,
            eta: 80,
            status: DownloadStatus::Downloading,
            child_path: None,
            child_filename: None,
            child_bytes: None,
            child_total: None,
            child_speed: None,
            child_eta: None,
            package_id: None,
        })
        .unwrap();
        assert!(without_group.get("package_id").is_none());

        std::fs::remove_file(path).ok();
    }
}
