pub struct CheckpointStore {
    pending: Vec<String>,
}

impl CheckpointStore {
    pub async fn append_wal(&self, id: u64, ev: &str) -> Result<(), String> {
        self.db.insert_event(id, ev).await
    }

    pub async fn load_checkpoint(&self, id: u64) -> Result<Option<String>, String> {
        let row = self.db.query_turn_wal(id).await?;
        Ok(row.filter(|cp| !cp.is_expired(self.ttl)))
    }

    pub fn drain_pending(&mut self) -> Vec<String> {
        std::mem::take(&mut self.pending)
    }
}
