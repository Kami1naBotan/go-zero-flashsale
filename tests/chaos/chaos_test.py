#!/usr/bin/env python3
"""FlashSale real infrastructure outage/recovery drills.

Stops actual Docker services instead of using transaction fault hooks. The test
proves durable outboxes, automatic reconnects, fail-soft reads, fail-closed
flash-sale admission, and Kafka Event Outbox recovery.
"""
from __future__ import annotations

from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))

import time

from tests.integration.support import (
    admin_login,
    compose,
    create_product,
    create_flash_sale,
    user_login,
    http,
    mysql,
    submit_order,
    wait_api,
    wait_order,
    wait_service_healthy,
    wait_sql_int,
)


def main():
    wait_api()
    admin_access_token = admin_login()
    user_access_token = user_login()
    suffix = str(int(time.time() * 1000))

    # 1) RabbitMQ down: SubmitOrder still persists Command Outbox; restore drains it.
    pid = create_product(admin_access_token, "flashsale-chaos-rabbit-product-" + suffix, 1, 100)
    sid = create_flash_sale(admin_access_token, "flashsale-chaos-rabbit-sale-" + suffix, pid, 1, 50)
    compose("stop", "rabbitmq")
    time.sleep(2)
    queued = submit_order(user_access_token, sid, "chaos-rabbit-" + suffix)
    if int(queued.get("code", -1)) not in (200, 202):
        raise RuntimeError(f"RabbitMQ-down submit should persist command: {queued}")
    wait_sql_int(f"SELECT COUNT(*) FROM order_command_outbox WHERE flash_sale_id={sid};", 1, 20)
    unpublished = int(mysql(f"SELECT COUNT(*) FROM order_command_outbox WHERE flash_sale_id={sid} AND published_at IS NULL;") or "0")
    if unpublished != 1:
        raise RuntimeError(f"expected unpublished command while RabbitMQ is down, got {unpublished}")
    compose("start", "rabbitmq")
    wait_service_healthy("rabbitmq")
    wait_order(user_access_token, sid, 90)
    wait_sql_int(f"SELECT COUNT(*) FROM order_command_outbox WHERE flash_sale_id={sid} AND published_at IS NOT NULL;", 1, 90)
    print("[chaos 1/4] RabbitMQ outage -> durable Command Outbox -> recovery passed")

    # 2) Kafka down: order still commits; Event Outbox remains durable then publishes after recovery.
    pid = create_product(admin_access_token, "flashsale-chaos-kafka-product-" + suffix, 1, 100)
    sid = create_flash_sale(admin_access_token, "flashsale-chaos-kafka-sale-" + suffix, pid, 1, 50)
    compose("stop", "kafka")
    time.sleep(2)
    submit_order(user_access_token, sid, "chaos-kafka-" + suffix)
    order = wait_order(user_access_token, sid, 60)
    order_id = order["order_id"]
    wait_sql_int(f"SELECT COUNT(*) FROM event_outbox WHERE event_type='order.created' AND aggregate_id='{order_id}';", 1, 20)
    unpublished = int(mysql(f"SELECT COUNT(*) FROM event_outbox WHERE event_type='order.created' AND aggregate_id='{order_id}' AND published_at IS NULL;") or "0")
    if unpublished != 1:
        raise RuntimeError("order.created should remain unpublished while Kafka is down")
    compose("start", "kafka")
    wait_service_healthy("kafka", 180)
    wait_sql_int(f"SELECT COUNT(*) FROM event_outbox WHERE event_type='order.created' AND aggregate_id='{order_id}' AND published_at IS NOT NULL;", 1, 120)
    print("[chaos 2/4] Kafka outage -> durable Event Outbox -> recovery passed")

    # 3) Redis down: product read degrades to MySQL, flash-sale write fails closed.
    pid = create_product(admin_access_token, "flashsale-chaos-redis-product-" + suffix, 1, 100)
    sid = create_flash_sale(admin_access_token, "flashsale-chaos-redis-sale-" + suffix, pid, 1, 50)
    compose("stop", "redis")
    time.sleep(2)
    product = http("GET", f"/api/v1/products/detail?id={pid}", timeout=8)
    if int(product.get("code", -1)) != 200:
        raise RuntimeError(f"product read should fail soft to MySQL while Redis is down: {product}")
    blocked = submit_order(user_access_token, sid, "chaos-redis-" + suffix)
    if int(blocked.get("code", -1)) != 503:
        raise RuntimeError(f"flash-sale admission must fail closed while Redis is down: {blocked}")
    compose("start", "redis")
    wait_service_healthy("redis")
    time.sleep(2)
    retried = submit_order(user_access_token, sid, "chaos-redis-" + suffix)
    if int(retried.get("code", -1)) not in (200, 202):
        raise RuntimeError(f"flash-sale ordering did not recover after Redis restart: {retried}")
    wait_order(user_access_token, sid, 90)
    print("[chaos 3/4] Redis fail-soft read / fail-closed write / reconnect passed")

    # 4) Flash-sale RPC process restart:
    # API recovers through etcd discovery without losing service availability.
    compose(
        "restart",
        "flashsale-rpc",
    )

    wait_api(120)

    public_list = http(
        "GET",
        "/api/v1/flash-sales?page=1&page_size=5",
    )

    if int(public_list.get("code", -1)) != 200:
        raise RuntimeError(
            "flash-sale RPC did not recover through etcd: "
            f"{public_list}"
        )

    print(
        "[chaos 4/4] flash-sale RPC restart "
        "+ etcd rediscovery passed"
    )

    print(
        "FLASHSALE REAL CHAOS TEST PASSED"
    )


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print("FLASHSALE REAL CHAOS TEST FAILED:", exc, file=sys.stderr)
        sys.exit(1)
