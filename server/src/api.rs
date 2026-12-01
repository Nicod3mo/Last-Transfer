//! HTTP API and static UI.
//!
//! - `GET  /health` — liveness for the platform's health checks
//! - `GET  /api/scenario` — the bundled normalized scenario
//! - `GET  /api/simulate?hold=60` or `?command=hold%20N2%2060s` — bundled scenario
//! - `POST /api/simulate` — `{"scenario": <normalized JSON, optional>, "hold_seconds": 60}`
//!   or `{"command": "hold N2 60s"}`
//! - `GET  /downloads/...` — the bundled feed, scenario input and normalized scenario

use std::{path::PathBuf, sync::Arc};

use axum::{
    Json, Router,
    extract::{
        DefaultBodyLimit, Query, State,
        rejection::{JsonRejection, QueryRejection},
    },
    http::{StatusCode, header},
    response::{IntoResponse, Response},
    routing::{any, get},
};
use serde::Deserialize;
use serde_json::{Value, json};
use tower_http::services::{ServeDir, ServeFile};

use crate::{
    BUNDLED_FEED_ZIP, BUNDLED_SCENARIO_INPUT_JSON, BUNDLED_SCENARIO_JSON, bundled_scenario,
    command,
    model::Scenario,
    sim::{self, MAX_HOLD_SECONDS},
};

/// Largest request body accepted: 256 KiB.
pub const MAX_BODY_BYTES: usize = 256 * 1024;

#[derive(Clone)]
struct AppState {
    bundled: Arc<Scenario>,
}

/// Builds the app. With `static_dir`, the built UI is served from it and
/// unknown non-API paths fall back to its `index.html`.
pub fn router(static_dir: Option<PathBuf>) -> Router {
    let state = AppState {
        bundled: Arc::new(bundled_scenario()),
    };
    let app = Router::new()
        .route("/health", get(health))
        .route("/api/scenario", get(scenario))
        .route("/api/simulate", get(simulate_get).post(simulate_post))
        .route("/api/{*rest}", any(api_not_found))
        .route("/downloads/port-meridian-gtfs.zip", get(download_feed))
        .route(
            "/downloads/port-meridian.scenario.json",
            get(download_scenario_input),
        )
        .route(
            "/downloads/port-meridian.normalized.json",
            get(download_normalized),
        )
        .layer(DefaultBodyLimit::max(MAX_BODY_BYTES))
        .with_state(state);
    match static_dir {
        Some(dir) => {
            let index = dir.join("index.html");
            app.fallback_service(ServeDir::new(dir).fallback(ServeFile::new(index)))
        }
        None => app,
    }
}

async fn health() -> Json<Value> {
    Json(json!({ "status": "ok" }))
}

async fn scenario() -> Response {
    json_text(BUNDLED_SCENARIO_JSON)
}

#[derive(Deserialize)]
struct SimulateQuery {
    hold: Option<i64>,
    command: Option<String>,
}

async fn simulate_get(
    State(state): State<AppState>,
    query: Result<Query<SimulateQuery>, QueryRejection>,
) -> Response {
    match query {
        Ok(Query(q)) => respond(&state.bundled, q.hold, q.command.as_deref()),
        Err(rejection) => error(StatusCode::BAD_REQUEST, rejection.body_text()),
    }
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct SimulateBody {
    scenario: Option<Value>,
    hold_seconds: Option<i64>,
    command: Option<String>,
}

async fn simulate_post(
    State(state): State<AppState>,
    body: Result<Json<SimulateBody>, JsonRejection>,
) -> Response {
    let body = match body {
        Ok(Json(body)) => body,
        Err(rejection) => return error(rejection.status(), rejection.body_text()),
    };
    match body.scenario {
        Some(value) => match Scenario::from_value(value) {
            Ok(uploaded) => respond(&uploaded, body.hold_seconds, body.command.as_deref()),
            Err(message) => error(StatusCode::UNPROCESSABLE_ENTITY, message),
        },
        None => respond(&state.bundled, body.hold_seconds, body.command.as_deref()),
    }
}

fn respond(scenario: &Scenario, hold: Option<i64>, command: Option<&str>) -> Response {
    let hold = match (hold, command) {
        (Some(_), Some(_)) => {
            return error(
                StatusCode::BAD_REQUEST,
                "Send either a hold or a command, not both.",
            );
        }
        (Some(seconds), None) => match u32::try_from(seconds) {
            Ok(seconds) if seconds <= MAX_HOLD_SECONDS => seconds,
            _ => {
                return error(
                    StatusCode::BAD_REQUEST,
                    format!("A hold must be between 0 and {MAX_HOLD_SECONDS} seconds."),
                );
            }
        },
        (None, Some(text)) => match command::parse(text).and_then(|c| c.resolve(scenario)) {
            Ok(seconds) => seconds,
            Err(message) => return error(StatusCode::BAD_REQUEST, message),
        },
        (None, None) => 0,
    };
    match sim::simulate(scenario, hold) {
        Ok(result) => Json(result).into_response(),
        Err(message) => error(StatusCode::UNPROCESSABLE_ENTITY, message),
    }
}

async fn api_not_found() -> Response {
    error(StatusCode::NOT_FOUND, "No such API endpoint.")
}

async fn download_feed() -> Response {
    (
        [
            (header::CONTENT_TYPE, "application/zip"),
            (
                header::CONTENT_DISPOSITION,
                "attachment; filename=\"port-meridian-gtfs.zip\"",
            ),
        ],
        BUNDLED_FEED_ZIP,
    )
        .into_response()
}

async fn download_scenario_input() -> Response {
    attachment_json(BUNDLED_SCENARIO_INPUT_JSON, "port-meridian.scenario.json")
}

async fn download_normalized() -> Response {
    attachment_json(BUNDLED_SCENARIO_JSON, "port-meridian.normalized.json")
}

fn json_text(body: &'static str) -> Response {
    ([(header::CONTENT_TYPE, "application/json")], body).into_response()
}

fn attachment_json(body: &'static str, filename: &str) -> Response {
    let disposition = format!("attachment; filename=\"{filename}\"");
    (
        [
            (header::CONTENT_TYPE, "application/json".to_string()),
            (header::CONTENT_DISPOSITION, disposition),
        ],
        body,
    )
        .into_response()
}

fn error(status: StatusCode, message: impl Into<String>) -> Response {
    (status, Json(json!({ "error": message.into() }))).into_response()
}
