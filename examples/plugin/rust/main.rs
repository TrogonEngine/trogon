#[path = "../../../content/plugin/rust/trogon.rs"]
mod trogon;

use std::collections::HashMap;

// Steer a crowd toward a goal. The process keeps the level and one distance
// field per goal between calls, so a tick costs one request and one table
// lookup per agent. The plugin README describes the contract.
const FAR: u32 = u32::MAX;

#[derive(Default)]
struct Service {
    width: u32,
    height: u32,
    solid: Vec<u8>,
    fields: HashMap<u32, Vec<u32>>, // distance to each goal, by cell
    built: u32,
    reused: u32,
}

fn word(bytes: &[u8]) -> u32 {
    u32::from_le_bytes(bytes[..4].try_into().unwrap())
}

impl Service {
    // Directions are 1 +x, 2 -x, 3 +z and 4 -z.
    fn neighbour(&self, at: u32, dir: u8) -> Option<u32> {
        let (x, z) = (at % self.width, at / self.width);
        match dir {
            1 if x + 1 < self.width => Some(at + 1),
            2 if x > 0 => Some(at - 1),
            3 if z + 1 < self.height => Some(at + self.width),
            4 if z > 0 => Some(at - self.width),
            _ => None,
        }
    }

    // Replace the level and drop the fields computed for the old one.
    fn load(&mut self, p: &[u8]) -> Result<Vec<u8>, String> {
        if p.len() < 8 {
            return Err("bad level".into());
        }
        let (w, h) = (word(p), word(&p[4..]));
        if w == 0 || h == 0 || w as u64 * h as u64 != (p.len() - 8) as u64 {
            return Err("bad level".into());
        }
        (self.width, self.height, self.solid) = (w, h, p[8..].to_vec());
        self.fields.clear();
        Ok(vec![])
    }

    // Flood outward from the goal once. Later batches reuse the result.
    fn flood(&self, goal: u32) -> Vec<u32> {
        let mut dist = vec![FAR; self.solid.len()];
        let mut queue = vec![goal];
        let mut head = 0;
        dist[goal as usize] = 0;
        while head < queue.len() {
            let at = queue[head];
            head += 1;
            for next in (1..=4).filter_map(|dir| self.neighbour(at, dir)) {
                if self.solid[next as usize] == 0 && dist[next as usize] == FAR {
                    dist[next as usize] = dist[at as usize] + 1;
                    queue.push(next);
                }
            }
        }
        dist
    }

    // One byte per agent: 0 arrived, a direction, or 255 for no route.
    fn steps(&mut self, p: &[u8]) -> Result<Vec<u8>, String> {
        let cells = self.solid.len() as u32;
        if cells == 0 {
            return Err("no level loaded".into());
        }
        if p.len() < 4 || p.len() % 4 != 0 {
            return Err("bad batch".into());
        }
        let goal = word(p);
        if goal >= cells || self.solid[goal as usize] != 0 {
            return Err("bad goal".into());
        }
        if self.fields.contains_key(&goal) {
            self.reused += 1;
        } else {
            if self.fields.len() >= 64 {
                self.fields.clear();
            }
            let dist = self.flood(goal);
            self.fields.insert(goal, dist);
            self.built += 1;
        }
        let dist = &self.fields[&goal];
        let mut out = Vec::with_capacity(p.len() / 4 - 1);
        for at in p[4..].chunks_exact(4).map(word) {
            if at >= cells {
                return Err("agent outside level".into());
            }
            let here = dist[at as usize];
            out.push(if here == FAR {
                255
            } else {
                let closer = |dir: &u8| self.neighbour(at, *dir).is_some_and(|next| dist[next as usize] < here);
                (1..=4).find(closer).unwrap_or(0)
            });
        }
        Ok(out)
    }
}

fn main() -> std::io::Result<()> {
    let mut service = Service::default();
    trogon::serve(|op, payload| match op {
        2 => service.load(payload),
        3 => service.steps(payload),
        4 => Ok([service.built.to_le_bytes(), service.reused.to_le_bytes()].concat()),
        _ => Err("unknown operation".into()),
    })
}
