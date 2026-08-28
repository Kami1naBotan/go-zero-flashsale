#!/usr/bin/env python3
"""FlashSale healthy-stack concurrency verification test.

Standard library only. It verifies duplicate user submissions and two activities
competing for one shared MySQL product inventory.
"""
from __future__ import annotations

from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))

import concurrent.futures
import os
import time

from tests.integration.support import (
    admin_login,
    create_product,
    create_flash_sale,
    expect_code,
    user_login,
    http,
    mysql,
    submit_order,
    wait_api,
)

USERS = int(os.getenv("FLASHSALE_LOAD_USERS", "50"))
STOCK = int(os.getenv("FLASHSALE_LOAD_STOCK", "10"))
PASSWORD = "loadtest123"


def main():
    wait_api()
    if STOCK <= 0 or USERS < STOCK:
        raise RuntimeError("require FLASHSALE_LOAD_USERS >= FLASHSALE_LOAD_STOCK > 0")

    suffix = str(int(time.time() * 1000))
    digest = "$2y$10$fMzyyCl62nC2xVRcGHmp5.erkSuhUt0QhAD70RNBwbqx2Ml6w352i"
    emails = [f"flashsale-load-{suffix}-{i}@example.com" for i in range(USERS)]
    values = ",".join("('%s','%s',1,'FlashSale load')" % (email, digest) for email in emails)
    mysql("INSERT INTO users(email,password_hash,status,description) VALUES " + values + ";")

    print(f"[load] logging in {USERS} isolated users")
    tokens = {}
    for email in emails:
        tokens[email] = user_login(email, PASSWORD)

    admin_access_token = admin_login()
    pid = create_product(admin_access_token, "flashsale-load-product-" + suffix, STOCK, 100)
    sid = create_flash_sale(admin_access_token, "flashsale-load-sale-" + suffix, pid, STOCK, 50)

    def submit_duplicate(item):
        email, attempt = item
        try:
            return submit_order(tokens[email], sid, f"load-{suffix}-{email}-{attempt}")
        except Exception as exc:
            return {"code": -1, "error": str(exc)}

    pairs = [(email, attempt) for email in emails for attempt in (1, 2)]
    with concurrent.futures.ThreadPoolExecutor(max_workers=min(80, len(pairs))) as pool:
        results = list(pool.map(submit_duplicate, pairs))
    accepted = sum(1 for result in results if int(result.get("code", -1)) in (200, 202))
    print(f"[load] duplicate-request phase submitted={len(pairs)}, accepted/queued={accepted}")

    deadline = time.time() + 60
    while time.time() < deadline:
        count = int(mysql(f"SELECT COUNT(*) FROM orders WHERE flash_sale_id={sid};") or "0")
        if count >= STOCK:
            break
        time.sleep(1)

    row = mysql(f"SELECT (SELECT COUNT(*) FROM orders WHERE flash_sale_id={sid}), (SELECT stock_quantity FROM flash_sales WHERE id={sid}), (SELECT stock_quantity FROM products WHERE id={pid});")
    orders, flash_sale_left, product_left = map(int, row.split("\t"))
    unique_users = int(mysql(f"SELECT COUNT(DISTINCT user_email) FROM orders WHERE flash_sale_id={sid};") or "0")
    if orders != STOCK or unique_users != orders or flash_sale_left != 0 or product_left != 0:
        raise RuntimeError(f"phase1 mismatch orders={orders}, unique={unique_users}, flash_sale={flash_sale_left}, product={product_left}")
    duplicates = int(mysql(f"SELECT COUNT(*) FROM (SELECT user_email,COUNT(*) c FROM orders WHERE flash_sale_id={sid} GROUP BY user_email HAVING c>1) x;") or "0")
    if duplicates != 0:
        raise RuntimeError("duplicate orders detected")
    print("[load] phase 1 passed: duplicate requests did not duplicate orders or oversell")

    shared_pid = create_product(admin_access_token, "flashsale-shared-product-" + suffix, STOCK, 120)
    sid_a = create_flash_sale(admin_access_token, "flashsale-shared-a-" + suffix, shared_pid, STOCK, 60)
    sid_b = create_flash_sale(admin_access_token, "flashsale-shared-b-" + suffix, shared_pid, STOCK, 60)

    def submit_shared(index_email):
        index, email = index_email
        target = sid_a if index % 2 == 0 else sid_b
        try:
            return submit_order(tokens[email], target, f"shared-{suffix}-{index}")
        except Exception as exc:
            return {"code": -1, "error": str(exc)}

    with concurrent.futures.ThreadPoolExecutor(max_workers=min(80, USERS)) as pool:
        list(pool.map(submit_shared, list(enumerate(emails))))

    deadline = time.time() + 60
    while time.time() < deadline:
        combined = int(mysql(f"SELECT COUNT(*) FROM orders WHERE flash_sale_id IN ({sid_a},{sid_b});") or "0")
        if combined >= STOCK:
            break
        time.sleep(1)

    combined = int(mysql(f"SELECT COUNT(*) FROM orders WHERE flash_sale_id IN ({sid_a},{sid_b});") or "0")
    product_left = int(mysql(f"SELECT stock_quantity FROM products WHERE id={shared_pid};") or "0")
    activity_left = [int(x) for x in mysql(f"SELECT stock_quantity FROM flash_sales WHERE id IN ({sid_a},{sid_b}) ORDER BY id;").splitlines() if x.strip()]
    if combined != STOCK:
        raise RuntimeError(f"cross-activity sales mismatch: expected {STOCK}, got {combined}")
    if product_left != 0 or len(activity_left) != 2 or min(activity_left) < 0 or sum(activity_left) != STOCK:
        raise RuntimeError(f"cross-activity stock mismatch product={product_left}, activities={activity_left}")

    print(f"[load] phase 2 passed: combined_orders={combined}, activity_left={activity_left}, product_left={product_left}")
    print("FLASHSALE LOAD TEST PASSED")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print("FLASHSALE LOAD TEST FAILED:", exc, file=sys.stderr)
        sys.exit(1)
