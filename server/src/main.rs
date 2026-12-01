use std::{env, net::SocketAddr, path::PathBuf};

/// Serves the API and, when `STATIC_DIR` holds a built UI, the web app.
/// `PORT` picks the port (default 8080).
#[tokio::main]
async fn main() {
    if let Err(err) = run().await {
        eprintln!("last-transfer: {err}");
        std::process::exit(1);
    }
}

async fn run() -> Result<(), Box<dyn std::error::Error>> {
    let port = match env::var("PORT") {
        Ok(value) => match value.trim().parse::<u16>() {
            Ok(port) if port > 0 => port,
            _ => {
                return Err(format!("PORT must be a number from 1 to 65535, got {value:?}").into());
            }
        },
        Err(_) => 8080,
    };
    let static_dir = env::var_os("STATIC_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|| PathBuf::from("../web/dist"));
    let static_dir = if static_dir.join("index.html").is_file() {
        Some(static_dir)
    } else {
        eprintln!(
            "last-transfer: no built UI in {} (set STATIC_DIR); serving the API only",
            static_dir.display()
        );
        None
    };

    let app = last_transfer::api::router(static_dir);
    let addr = SocketAddr::from(([0, 0, 0, 0], port));
    let listener = tokio::net::TcpListener::bind(addr).await?;
    println!("last-transfer listening on http://{addr}");
    axum::serve(listener, app)
        .with_graceful_shutdown(shutdown_signal())
        .await?;
    Ok(())
}

async fn shutdown_signal() {
    let ctrl_c = async {
        let _ = tokio::signal::ctrl_c().await;
    };
    #[cfg(unix)]
    let terminate = async {
        if let Ok(mut signal) =
            tokio::signal::unix::signal(tokio::signal::unix::SignalKind::terminate())
        {
            signal.recv().await;
        }
    };
    #[cfg(not(unix))]
    let terminate = std::future::pending::<()>();
    tokio::select! {
        () = ctrl_c => {}
        () = terminate => {}
    }
}
