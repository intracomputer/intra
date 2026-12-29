use std::collections::HashMap;

/// Counts each word in `text`.
fn counts(text: &str) -> HashMap<&str, usize> {
    let mut out = HashMap::new();
    for word in text.split_whitespace() {
        *out.entry(word).or_insert(0) += 1;
    }
    out
}

fn main() {
    let text = "one viewer for every file one viewer";
    for (word, n) in counts(text) {
        println!("{word}: {n}");
    }
}
