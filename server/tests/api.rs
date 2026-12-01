use std::path::PathBuf;

use axum::{
    body::Body,
    http::{Method, Request, StatusCode, header},
};
use http_body_util::BodyExt;
use last_transfer::{BUNDLED_SCENARIO_INPUT_JSON, BUNDLED_SCENARIO_JSON, api::router};
use serde_json::{Value, json};
use tower::ServiceExt;

async fn send(app: axum::Router, request: Request<Body>) -> (StatusCode, Option<String>, Vec<u8>) {
    let response = app.oneshot(request).await.unwrap();
    let status = response.status();
    let content_type = response
        .headers()
        .get(header::CONTENT_TYPE)
        .map(|v| v.to_str().unwrap().to_string());
    let body = response
        .into_body()
        .collect()
        .await
        .unwrap()
        .to_bytes()
        .to_vec();
    (status, content_type, body)
}

async fn get_json(uri: &str) -> (StatusCode, Value) {
    let request = Request::get(uri).body(Body::empty()).unwrap();
    let (status, _, body) = send(router(None), request).await;
    (status, serde_json::from_slice(&body).unwrap())
}

async fn post_json(body: Value) -> (StatusCode, Value) {
    let request = Request::builder()
        .method(Method::POST)
        .uri("/api/simulate")
        .header(header::CONTENT_TYPE, "application/json")
        .body(Body::from(body.to_string()))
        .unwrap();
    let (status, _, body) = send(router(None), request).await;
    (status, serde_json::from_slice(&body).unwrap())
}

#[tokio::test]
async fn health_is_ok() {
    let (status, body) = get_json("/health").await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body, json!({ "status": "ok" }));
}

#[tokio::test]
async fn bundled_hold_of_60_saves_all_eight() {
    let (status, body) = get_json("/api/simulate?hold=60").await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["hold_seconds"], 60);
    assert_eq!(body["group"]["reaches_bus_stop_text"], "24:01:00");
    assert_eq!(body["outcome"]["riders_saved"], 8);
    assert_eq!(body["outcome"]["added_onboard_passenger_minutes"], 20.0);
}

#[tokio::test]
async fn bundled_hold_of_59_saves_nobody() {
    let (status, body) = get_json("/api/simulate?hold=59").await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["outcome"]["riders_saved"], 0);
    assert_eq!(body["outcome"]["makes_it"], false);
}

#[tokio::test]
async fn text_command_drives_the_same_simulation() {
    let (status, body) = post_json(json!({ "command": "hold N2 60s" })).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["hold_seconds"], 60);
    assert_eq!(body["outcome"]["riders_saved"], 8);

    let (status, body) = get_json("/api/simulate?command=hold%20N2%2059s").await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["hold_seconds"], 59);
}

#[tokio::test]
async fn command_for_another_route_is_rejected() {
    let (status, body) = post_json(json!({ "command": "hold R1 60s" })).await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
    assert!(body["error"].as_str().unwrap().contains("Only N2"));
}

#[tokio::test]
async fn uploaded_normalized_scenario_is_simulated() {
    let scenario: Value = serde_json::from_str(BUNDLED_SCENARIO_JSON).unwrap();
    let (status, body) = post_json(json!({ "scenario": scenario, "hold_seconds": 60 })).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(body["outcome"]["riders_saved"], 8);
}

#[tokio::test]
async fn raw_scenario_upload_gets_a_helpful_error() {
    let raw: Value = serde_json::from_str(BUNDLED_SCENARIO_INPUT_JSON).unwrap();
    let (status, body) = post_json(json!({ "scenario": raw, "hold_seconds": 60 })).await;
    assert_eq!(status, StatusCode::UNPROCESSABLE_ENTITY);
    assert!(
        body["error"]
            .as_str()
            .unwrap()
            .contains("lasttransfer-import")
    );
}

#[tokio::test]
async fn bad_holds_are_rejected() {
    for uri in [
        "/api/simulate?hold=1801",
        "/api/simulate?hold=-1",
        "/api/simulate?hold=soon",
    ] {
        let (status, body) = get_json(uri).await;
        assert_eq!(status, StatusCode::BAD_REQUEST, "{uri}");
        assert!(body["error"].is_string(), "{uri}");
    }
    let (status, _) = post_json(json!({ "hold_seconds": 60, "command": "hold N2 60s" })).await;
    assert_eq!(status, StatusCode::BAD_REQUEST);
}

#[tokio::test]
async fn oversized_body_is_rejected() {
    let padding = "x".repeat(300 * 1024);
    let request = Request::builder()
        .method(Method::POST)
        .uri("/api/simulate")
        .header(header::CONTENT_TYPE, "application/json")
        .body(Body::from(json!({ "command": padding }).to_string()))
        .unwrap();
    let (status, _, _) = send(router(None), request).await;
    assert_eq!(status, StatusCode::PAYLOAD_TOO_LARGE);
}

#[tokio::test]
async fn bundled_feed_is_downloadable() {
    let request = Request::get("/downloads/port-meridian-gtfs.zip")
        .body(Body::empty())
        .unwrap();
    let (status, content_type, body) = send(router(None), request).await;
    assert_eq!(status, StatusCode::OK);
    assert_eq!(content_type.as_deref(), Some("application/zip"));
    assert!(body.starts_with(b"PK\x03\x04"));
}

#[tokio::test]
async fn unknown_api_path_is_a_json_404() {
    let (status, body) = get_json("/api/nope").await;
    assert_eq!(status, StatusCode::NOT_FOUND);
    assert!(body["error"].is_string());
}

#[tokio::test]
async fn built_ui_is_served_with_a_fallback_to_index() {
    let dir: PathBuf =
        std::env::temp_dir().join(format!("last-transfer-ui-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    std::fs::write(dir.join("index.html"), "<h1>Last Transfer</h1>").unwrap();
    for uri in ["/", "/some/client/route"] {
        let request = Request::get(uri).body(Body::empty()).unwrap();
        let (status, _, body) = send(router(Some(dir.clone())), request).await;
        assert_eq!(status, StatusCode::OK, "{uri}");
        assert!(
            String::from_utf8(body).unwrap().contains("Last Transfer"),
            "{uri}"
        );
    }
    let (status, _, _) = send(
        router(Some(dir.clone())),
        Request::get("/health").body(Body::empty()).unwrap(),
    )
    .await;
    assert_eq!(status, StatusCode::OK);
    std::fs::remove_dir_all(&dir).ok();
}
