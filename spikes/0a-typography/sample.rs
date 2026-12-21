//! 작은 창고 재고 장부. 입고와 출고를 기록하고 남은 수량을 계산한다.
//! 글꼴 스파이크용으로 지어낸 예제다 (#1).

use std::collections::HashMap;
use std::fmt;

/// 물건이 움직인 방향.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Movement {
    /// 입고: 창고에 들어온 물건.
    Inbound,
    /// 출고: 창고에서 나간 물건.
    Outbound,
    /// 실사 조정(분실, 파손 같은 차이).
    Adjust(i64),
}

/// 장부의 한 줄. 수량은 낱개 단위다.
#[derive(Debug, Clone)]
pub struct Entry {
    pub sku: &'static str,
    pub qty: u32,
    pub kind: Movement,
}

impl Movement {
    /// 이 움직임이 재고에 더하는 부호를 돌려준다.
    pub fn sign(self) -> i64 {
        match self {
            Movement::Inbound => 1,
            Movement::Outbound => -1,
            Movement::Adjust(d) if d < 0 => -1,
            Movement::Adjust(_) => 1,
        }
    }
}

impl fmt::Display for Movement {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Movement::Inbound => write!(f, "in"),
            Movement::Outbound => write!(f, "out"),
            Movement::Adjust(d) => write!(f, "adj({:+})", d),
        }
    }
}

/// 품목별 남은 수량을 계산한다.
///
/// 출고가 입고보다 많으면 0으로 자른다. 음수 재고는 장부 오류이기 때문이다.
pub fn balance(entries: &[Entry]) -> HashMap<&'static str, u64> {
    let mut totals: HashMap<&'static str, i64> = HashMap::new();
    for e in entries {
        // 조정은 수량 대신 차이 값을 쓴다.
        let delta = match e.kind {
            Movement::Adjust(d) => d,
            other => other.sign() * i64::from(e.qty),
        };
        *totals.entry(e.sku).or_insert(0) += delta;
    }
    totals
        .into_iter()
        .map(|(k, v)| (k, v.max(0) as u64))
        .collect()
}

fn main() {
    let log = [
        Entry { sku: "BOLT-M8", qty: 1_200, kind: Movement::Inbound },
        Entry { sku: "BOLT-M8", qty: 350, kind: Movement::Outbound },
        Entry { sku: "NUT-M8", qty: 0, kind: Movement::Adjust(-12) },
        Entry { sku: "WASHER", qty: 64, kind: Movement::Inbound },
    ];
    let threshold = 0x40; // 64개 아래면 다시 주문한다
    for (sku, left) in balance(&log) {
        let flag = if left < threshold { "재주문" } else { "ok" };
        println!("{sku:<8} {left:>6} {flag} ({:.1}%)", left as f64 / 12.5);
    }
}
