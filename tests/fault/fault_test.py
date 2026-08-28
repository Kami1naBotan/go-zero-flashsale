#!/usr/bin/env python3
"""Deterministic FlashSale transaction/message failure-window tests.

Requires FAULT_INJECTION_ENABLED=true on the flash-sale RPC container. Each Redis fault key is
consumed once, so the next retry demonstrates the recovery path.
"""
from __future__ import annotations

from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))

import time
import uuid

from tests.integration.support import (
    admin_login,
    create_product,
    create_flash_sale,
    expect_code,
    user_login,
    http,
    mysql,
    order_result,
    redis_cli,
    submit_order,
    wait_api,
    wait_order,
    wait_sql_int,
)

PREFIX = "flashsale:fault:"


def arm(point: str):
    redis_cli("SET", PREFIX + point, "1", "EX", "600")


def wait_zero(sql: str, seconds=30):
    deadline = time.time() + seconds
    while time.time() < deadline:
        if int(mysql(sql) or "0") == 0:
            return
        time.sleep(0.5)
    raise RuntimeError("condition did not become zero: " + sql)


def new_case(admin_access_token: str, suffix: str, name: str, stock: int = 1):
    pid = create_product(admin_access_token, f"flashsale-fault-{name}-product-{suffix}", stock, 100)
    sid = create_flash_sale(admin_access_token, f"flashsale-fault-{name}-sale-{suffix}", pid, stock, 50)
    return pid, sid


def main():
    wait_api()
    admin_access_token = admin_login()
    user_access_token = user_login()
    email = "demo@example.com"
    suffix = str(int(time.time() * 1000))

    # 1) Redis reserved but durable command not written -> compensate and retry.
    _, sid = new_case(admin_access_token, suffix, "submit")
    idempotency_key = "fault-submit-" + suffix
    arm("submit_after_reserve_before_outbox")
    failed = submit_order(user_access_token, sid, idempotency_key)
    if int(failed.get("code", -1)) != 503:
        raise RuntimeError(f"submit-before-outbox fault not triggered: {failed}")
    command_count = int(mysql(f"SELECT COUNT(*) FROM order_command_outbox WHERE user_email='{email}' AND flash_sale_id={sid};") or "0")
    stock = int(redis_cli("GET", f"flashsale:stock:{sid}") or "-1")
    if command_count != 0 or stock != 1:
        raise RuntimeError(f"submit compensation mismatch command_count={command_count}, redis_stock={stock}")
    retry = submit_order(user_access_token, sid, idempotency_key)
    if int(retry.get("code", -1)) not in (200, 202):
        raise RuntimeError(f"retry after compensation failed: {retry}")
    wait_order(user_access_token, sid)
    print("[fault 1/6] reserve-before-outbox compensation passed")

    # 2) Inbox inserted, then transaction fails -> whole transaction rolls back; redelivery succeeds.
    _, sid = new_case(admin_access_token, suffix, "inbox")
    arm("order_after_inbox_before_business")
    submit = submit_order(user_access_token, sid, "fault-inbox-" + suffix)
    if int(submit.get("code", -1)) not in (200, 202):
        raise RuntimeError(f"inbox fault submit failed: {submit}")
    order = wait_order(user_access_token, sid)
    order_count = int(mysql(f"SELECT COUNT(*) FROM orders WHERE flash_sale_id={sid};") or "0")
    inbox_count = int(mysql(f"SELECT COUNT(*) FROM message_inbox mi JOIN order_command_outbox oc ON oc.message_id=mi.id WHERE oc.flash_sale_id={sid};") or "0")
    if order_count != 1 or inbox_count != 1:
        raise RuntimeError(f"inbox rollback/redelivery mismatch orders={order_count}, inbox={inbox_count}, result={order}")
    print("[fault 2/6] inbox transaction rollback + RabbitMQ redelivery passed")

    # 3) DB committed but consumer ACK lost -> same MessageID redelivered, Inbox absorbs duplicate.
    _, sid = new_case(admin_access_token, suffix, "ack")
    arm("order_after_commit_before_ack")
    submit_order(user_access_token, sid, "fault-ack-" + suffix)
    wait_order(user_access_token, sid)
    time.sleep(2)
    order_count = int(mysql(f"SELECT COUNT(*) FROM orders WHERE flash_sale_id={sid};") or "0")
    inbox_count = int(mysql(f"SELECT COUNT(*) FROM message_inbox mi JOIN order_command_outbox oc ON oc.message_id=mi.id WHERE oc.flash_sale_id={sid};") or "0")
    product_left = int(mysql(f"SELECT p.stock_quantity FROM products p JOIN flash_sales s ON s.product_id=p.id WHERE s.id={sid};") or "-1")
    if order_count != 1 or inbox_count != 1 or product_left != 0:
        raise RuntimeError(f"commit-before-ack duplicate protection failed orders={order_count}, inbox={inbox_count}, product={product_left}")
    print("[fault 3/6] commit-before-ACK duplicate delivery passed")

    # 4) RabbitMQ confirm succeeded but Outbox mark failed -> same MessageID is published again.
    wait_zero("SELECT COUNT(*) FROM order_command_outbox WHERE published_at IS NULL AND terminal_at IS NULL;")
    _, sid = new_case(admin_access_token, suffix, "commandmark")
    arm("command_after_publish_before_mark")
    submit_order(user_access_token, sid, "fault-commandmark-" + suffix)
    wait_order(user_access_token, sid)
    attempts = wait_sql_int(f"SELECT COALESCE(MAX(attempts),0) FROM order_command_outbox WHERE flash_sale_id={sid};", 2, 60)
    order_count = int(mysql(f"SELECT COUNT(*) FROM orders WHERE flash_sale_id={sid};") or "0")
    inbox_count = int(mysql(f"SELECT COUNT(*) FROM message_inbox mi JOIN order_command_outbox oc ON oc.message_id=mi.id WHERE oc.flash_sale_id={sid};") or "0")
    if order_count != 1 or inbox_count != 1 or attempts < 2:
        raise RuntimeError(f"command confirm/mark retry mismatch attempts={attempts}, orders={order_count}, inbox={inbox_count}")
    print("[fault 4/6] RabbitMQ confirm-before-mark retry passed")

    # 5) Kafka accepted EventID but Outbox mark failed.
    # The same durable EventID must be retried and eventually marked published.
    # The current service boundary verifies reliable Kafka publication; downstream
    # consumer-specific inboxes belong to their owning services.
    wait_zero(
        "SELECT COUNT(*) "
        "FROM event_outbox "
        "WHERE published_at IS NULL;"
    )

    _, sid = new_case(
        admin_access_token,
        suffix,
        "eventmark",
    )

    arm(
        "event_after_publish_before_mark"
    )

    submit_order(
        user_access_token,
        sid,
        "fault-eventmark-" + suffix,
    )

    order = wait_order(
        user_access_token,
        sid,
    )

    order_id = order["order_id"]

    attempts = wait_sql_int(
        f"SELECT COALESCE(MAX(attempts),0) "
        f"FROM event_outbox "
        f"WHERE event_type='order.created' "
        f"AND aggregate_id='{order_id}';",
        2,
        60,
    )

    event_id = mysql(
        f"SELECT event_id "
        f"FROM event_outbox "
        f"WHERE event_type='order.created' "
        f"AND aggregate_id='{order_id}' "
        f"LIMIT 1;"
    )

    if not event_id:
        raise RuntimeError(
            "order.created outbox not found"
        )

    row_count = int(
        mysql(
            f"SELECT COUNT(*) "
            f"FROM event_outbox "
            f"WHERE event_type='order.created' "
            f"AND aggregate_id='{order_id}' "
            f"AND event_id='{event_id}';"
        ) or "0"
    )

    published_count = wait_sql_int(
        f"SELECT COUNT(*) "
        f"FROM event_outbox "
        f"WHERE event_id='{event_id}' "
        f"AND published_at IS NOT NULL;",
        1,
        60,
    )

    if (
        attempts < 2
        or row_count != 1
        or published_count != 1
    ):
        raise RuntimeError(
            "Kafka publish-before-mark retry mismatch: "
            f"event_id={event_id}, "
            f"attempts={attempts}, "
            f"rows={row_count}, "
            f"published={published_count}"
        )

    print(
        "[fault 5/6] Kafka publish-before-mark "
        "stable EventID retry passed"
    )

    # 6) Payment/order rows updated but payment.paid Outbox insertion is interrupted -> rollback, then safe retry.
    _, sid = new_case(admin_access_token, suffix, "payment")
    submit_order(user_access_token, sid, "fault-payment-order-" + suffix)
    order = wait_order(user_access_token, sid)
    order_id = order["order_id"]
    payment = expect_code(http("POST", "/api/v1/payments", {"order_id": order_id}, user_access_token), label="fault payment create")
    payment_id = payment["payment_id"]
    trade_id = "fault-trade-" + str(uuid.uuid4())
    arm("payment_after_update_before_event")
    first = http("POST", "/api/v1/dev/payments/mock", {"order_id": order_id, "provider_transaction_id": trade_id}, user_access_token)
    if int(first.get("code", -1)) != 503:
        raise RuntimeError(f"payment transaction fault not triggered: {first}")
    state = mysql(f"SELECT p.status,o.status FROM payments p JOIN orders o ON o.id=p.order_id WHERE p.id='{payment_id}';")
    paid_events = int(mysql(f"SELECT COUNT(*) FROM event_outbox WHERE event_type='payment.paid' AND aggregate_id='{payment_id}';") or "0")
    if state != "PENDING\tPENDING_PAYMENT" or paid_events != 0:
        raise RuntimeError(f"payment rollback failed state={state!r}, payment.paid events={paid_events}")
    second = expect_code(http("POST", "/api/v1/dev/payments/mock", {"order_id": order_id, "provider_transaction_id": trade_id}, user_access_token), label="payment retry")
    if second.get("status") != "PAID":
        raise RuntimeError(f"payment retry did not reach PAID: {second}")
    paid_events = int(mysql(f"SELECT COUNT(*) FROM event_outbox WHERE event_type='payment.paid' AND aggregate_id='{payment_id}';") or "0")
    if paid_events != 1:
        raise RuntimeError(f"expected exactly one payment.paid event, got {paid_events}")
    result = expect_code(order_result(user_access_token, sid), label="payment result")
    if result.get("status") != "PAID":
        raise RuntimeError(f"order did not become PAID: {result}")
    print("[fault 6/6] payment transaction rollback + retry passed")

    print("FLASHSALE DETERMINISTIC FAULT TEST PASSED")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print("FLASHSALE DETERMINISTIC FAULT TEST FAILED:", exc, file=sys.stderr)
        sys.exit(1)
