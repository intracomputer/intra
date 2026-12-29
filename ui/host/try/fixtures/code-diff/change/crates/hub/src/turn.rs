use crate::checkpoint::CheckpointStore;
use crate::worktree::WorktreeGuard;

/// Runs one turn of a thread: dispatch first, titles later.
pub struct TurnRunner {
    store: CheckpointStore,
    backoff_ms: u64,
}

impl TurnRunner {
    pub fn new(store: CheckpointStore) -> Self {
        Self { store, backoff_ms: 250 }
    }

    fn backoff(&self) -> u64 {
        self.backoff_ms * 2
    }

    pub async fn resume_or_start(&mut self, id: u64) -> Result<(), String> {
        let g = WorktreeGuard::acquire(id)?;
        let cp = self.store.load_checkpoint(id).await?;
        let s = match cp {
            Some(c) => self.rehydrate(c).await?,
            None => self.spawn_cli(id).await?,
        };
        // Dispatch first; title runs async
        self.spawn_async_title(id);
        loop {
            for m in self.store.drain_pending() {
                s.steer_step(m).await?;
            }
            match s.poll().await {
                Ok(ev) => self.store.append_wal(id, &ev).await?,
                Err(e) if e.recoverable() => {
                    // Resume net cut / SIGKILL
                    tokio::time::sleep(self.backoff()).await;
                    return Box::pin(self.resume_or_start(id)).await;
                }
                Err(e) => return Err(e.to_string()),
            }
        }
        drop(g);
        Ok(())
    }

    fn spawn_async_title(&self, id: u64) {
        let _ = id;
    }
}

/// Run summaries shown in the thread list.
pub fn summarize(lines: &[String]) -> String {
    let mut out = String::new();
    for l in lines {
        if l.trim().is_empty() {
            continue;
        }
        out.push_str(l.trim());
        out.push('\n');
    }
    out
}

/// How long a run waited before its first event.
pub fn first_event_wait(started_ms: u64, first_ms: u64) -> u64 {
    first_ms.saturating_sub(started_ms)
}

/// Whether a run is worth a title.
pub fn wants_title(events: usize, chars: usize) -> bool {
    events > 2 && chars > 40
}

/// The label a stopped run shows.
pub fn stopped_label(code: i32) -> &'static str {
    match code {
        0 => "done",
        130 => "stopped",
        137 => "killed",
        _ => "failed",
    }
}

/// Clamp a backoff to its ceiling.
pub fn clamp_backoff(ms: u64) -> u64 {
    ms.min(30_000)
}
