#!/usr/bin/env python3
"""Database/message consistency audit for FlashSale."""
from __future__ import annotations

from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))

import time

from tests.integration.support import mysql, wait_api


def count(sql: str) -> int:
    return int(mysql(sql) or "0")


def wait_for_drain(
    seconds=120,
):
    deadline = time.time() + seconds
    last = None

    while time.time() < deadline:
        state = (
            count(
                "SELECT COUNT(*) "
                "FROM order_command_outbox "
                "WHERE published_at IS NULL "
                "AND terminal_at IS NULL;"
            ),
            count(
                "SELECT COUNT(*) "
                "FROM event_outbox "
                "WHERE published_at IS NULL;"
            ),
        )

        last = state

        if state == (0, 0):
            return

        time.sleep(2)

    raise RuntimeError(
        "outbox pipeline did not drain: "
        f"commands/events={last}"
    )


def assert_zero(label: str, sql: str):
    value = count(sql)
    if value != 0:
        raise RuntimeError(f"{label}: expected 0, got {value}")
    print(f"[audit] {label}: OK")


def main():
    wait_api()
    wait_for_drain()

    assert_zero("negative product stock", "SELECT COUNT(*) FROM products WHERE stock_quantity < 0;")
    assert_zero("negative flash sale stock", "SELECT COUNT(*) FROM flash_sales WHERE stock_quantity < 0;")
    assert_zero("duplicate order per user/activity", "SELECT COUNT(*) FROM (SELECT user_email,flash_sale_id,COUNT(*) c FROM orders GROUP BY user_email,flash_sale_id HAVING c>1) x;")
    assert_zero("duplicate payment per order", "SELECT COUNT(*) FROM (SELECT order_id,COUNT(*) c FROM payments GROUP BY order_id HAVING c>1) x;")
    assert_zero("duplicate non-null provider trade IDs", "SELECT COUNT(*) FROM (SELECT provider_transaction_id,COUNT(*) c FROM payments WHERE provider_transaction_id IS NOT NULL GROUP BY provider_transaction_id HAVING c>1) x;")
    assert_zero("PAID payment with non-PAID order", "SELECT COUNT(*) FROM payments p JOIN orders o ON o.id=p.order_id WHERE p.status='PAID' AND o.status<>'PAID';")
    assert_zero("PAID order without PAID payment", "SELECT COUNT(*) FROM orders o LEFT JOIN payments p ON p.order_id=o.id AND p.status='PAID' WHERE o.status='PAID' AND p.id IS NULL;")
    assert_zero("orders missing order.created outbox", "SELECT COUNT(*) FROM orders o LEFT JOIN event_outbox eo ON eo.aggregate_id=o.id AND eo.event_type='order.created' WHERE eo.event_id IS NULL;")
    assert_zero("payments missing payment.created outbox", "SELECT COUNT(*) FROM payments p LEFT JOIN event_outbox eo ON eo.aggregate_id=p.id AND eo.event_type='payment.created' WHERE eo.event_id IS NULL;")
    assert_zero("PAID payments missing payment.paid outbox", "SELECT COUNT(*) FROM payments p LEFT JOIN event_outbox eo ON eo.aggregate_id=p.id AND eo.event_type='payment.paid' WHERE p.status='PAID' AND eo.event_id IS NULL;")
    assert_zero("nonterminal commands left unpublished", "SELECT COUNT(*) FROM order_command_outbox WHERE published_at IS NULL AND terminal_at IS NULL;")
    assert_zero("orders without a committed RabbitMQ inbox", "SELECT COUNT(*) FROM orders o WHERE NOT EXISTS (SELECT 1 FROM order_command_outbox oc JOIN message_inbox mi ON mi.id=oc.message_id WHERE oc.user_email=o.user_email AND oc.flash_sale_id=o.flash_sale_id);")

    totals = mysql("SELECT (SELECT COUNT(*) FROM orders),(SELECT COUNT(*) FROM payments),(SELECT COUNT(*) FROM order_command_outbox),(SELECT COUNT(*) FROM event_outbox);")
    print("[audit] totals orders/payments/command_outbox/event_outbox =", totals.replace("\t", "/"))
    print("FLASHSALE CONSISTENCY AUDIT PASSED")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print("FLASHSALE CONSISTENCY AUDIT FAILED:", exc, file=sys.stderr)
        sys.exit(1)
