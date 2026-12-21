mod inventory;
mod report;

use inventory::Inventory;

/// 창고에 물건을 들이고 내보낸 뒤 총액을 찍는다.
fn main() {
    let mut store = Inventory::new();
    store.receive("연필", 120, 500);
    store.receive("공책", 40, 1500);

    if !store.ship("공책", 50) {
        println!("공책 재고가 모자랍니다");
    }

    println!("총액: {}", report::format_won(store.total_value()));
}
