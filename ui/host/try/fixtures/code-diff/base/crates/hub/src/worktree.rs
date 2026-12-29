pub struct WorktreeGuard {
    dir: String,
    auto_prune: bool,
}

impl WorktreeGuard {
    pub fn acquire(id: u64) -> Result<Self, String> {
        let dir = format!("/tmp/wt-{id}");
        Ok(Self { dir, auto_prune: false })
    }
}
