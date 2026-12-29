pub struct WorktreeGuard {
    dir: String,
    auto_prune: bool,
}

impl WorktreeGuard {
    pub fn acquire(id: u64) -> Result<Self, String> {
        // APFS copy-on-write clone shares build cache
        let dir = apfs_clone_worktree(id)?;
        Ok(Self { dir, auto_prune: true })
    }
}
