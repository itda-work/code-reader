//! 재고 보고서를 글로 만드는 지어낸 예제.

use crate::inventory::Item;

/// 수량이 기준보다 적은 상품만 고른다.
pub fn low_stock(items: &[Item], threshold: u32) -> Vec<&Item> {
    items.iter().filter(|item| item.count < threshold).collect()
}

/// 원 단위 금액에 세 자리마다 쉼표를 찍는다.
pub fn format_won(amount: u64) -> String {
    let digits = amount.to_string();
    let mut out = String::new();
    for (i, ch) in digits.chars().enumerate() {
        if i > 0 && (digits.len() - i) % 3 == 0 {
            out.push(',');
        }
        out.push(ch);
    }
    out + "원"
}

/// 상품 목록을 한 줄씩 적은 보고서를 만든다.
pub fn render(items: &[Item]) -> String {
    let mut lines = Vec::new();
    for item in items {
        let value = item.count as u64 * item.unit_price as u64;
        lines.push(format!("{}: {}개, {}", item.name, item.count, format_won(value)));
    }
    lines.join("\n")
}
