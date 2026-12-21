//! 창고 재고를 다루는 지어낸 예제.

use std::collections::HashMap;

/// 상품 하나의 재고 기록.
#[derive(Debug, Clone)]
pub struct Item {
    pub name: String,
    pub count: u32,
    pub unit_price: u32,
}

/// 창고 전체. 상품 이름으로 찾는다.
pub struct Inventory {
    items: HashMap<String, Item>,
}

impl Inventory {
    /// 빈 창고를 만든다.
    pub fn new() -> Self {
        Inventory { items: HashMap::new() }
    }

    /// 상품을 들인다. 이미 있으면 수량만 더한다.
    pub fn receive(&mut self, name: &str, count: u32, unit_price: u32) {
        let entry = self.items.entry(name.to_string()).or_insert(Item {
            name: name.to_string(),
            count: 0,
            unit_price,
        });
        entry.count += count;
    }

    /// 상품을 내보낸다. 재고가 모자라면 아무것도 바꾸지 않고 거짓을 돌려준다.
    pub fn ship(&mut self, name: &str, count: u32) -> bool {
        match self.items.get_mut(name) {
            Some(item) if item.count >= count => {
                item.count -= count;
                true
            }
            _ => false,
        }
    }

    /// 창고에 있는 모든 상품의 값어치를 더한다.
    pub fn total_value(&self) -> u64 {
        self.items
            .values()
            .map(|item| item.count as u64 * item.unit_price as u64)
            .sum()
    }
}
