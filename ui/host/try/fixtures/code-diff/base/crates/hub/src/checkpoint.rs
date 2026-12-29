pub struct CheckpointStore {
    pending: Vec<String>,
}

impl CheckpointStore {
    pub fn drain_pending(&mut self) -> Vec<String> {
        std::mem::take(&mut self.pending)
    }
}
