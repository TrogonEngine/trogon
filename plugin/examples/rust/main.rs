#[path = "../../rust/trogon.rs"]
mod trogon;

// Choose the first highest-scoring cell. A score of zero rules a cell out.
fn main() -> std::io::Result<()> {
    trogon::serve(|op, scores| {
        if op != 2 {
            return Err("unknown operation".into());
        }
        let best = scores.iter().copied().max().unwrap_or(0);
        if best == 0 {
            return Err("no goal".into());
        }
        let index = scores.iter().position(|&score| score == best).unwrap();
        Ok((index as u32).to_le_bytes().to_vec())
    })
}
