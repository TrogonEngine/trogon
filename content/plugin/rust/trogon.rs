//! Trogon process plugin server. Include as a module in a Rust 2021 project.
use std::io::{self, Read, Write};

/// Handle one request at a time. stdout belongs exclusively to the protocol.
pub fn serve(mut handle: impl FnMut(u32, &[u8]) -> Result<Vec<u8>, String>) -> io::Result<()> {
    const LIMIT: usize = 1 << 20;
    let mut input = io::stdin().lock();
    let mut output = io::stdout().lock();
    let mut started = false;
    loop {
        let mut h = [0u8; 16];
        input.read_exact(&mut h)?;
        let op = u32::from_le_bytes(h[8..12].try_into().unwrap());
        let size = u32::from_le_bytes(h[12..].try_into().unwrap()) as usize;
        if &h[..4] != b"TGP1" || size > LIMIT || (op < 2 && size != 0) || (op == 0) == started {
            return Err(io::Error::new(io::ErrorKind::InvalidData, "invalid TGP1 request"));
        }
        let mut body = vec![0; size];
        input.read_exact(&mut body)?;
        let (status, reply) = if op < 2 {
            (0_u32, vec![])
        } else {
            match handle(op, &body) {
                Ok(data) => (0, data),
                Err(message) => (1, message.into_bytes()),
            }
        };
        if reply.len() > LIMIT {
            return Err(io::Error::new(io::ErrorKind::InvalidData, "oversized reply"));
        }
        h[8..12].copy_from_slice(&status.to_le_bytes());
        h[12..].copy_from_slice(&(reply.len() as u32).to_le_bytes());
        output.write_all(&h)?;
        output.write_all(&reply)?;
        output.flush()?;
        if op == 1 {
            return Ok(());
        }
        started = true;
    }
}
