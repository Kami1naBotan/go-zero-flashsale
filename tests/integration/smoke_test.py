#!/usr/bin/env python3
from __future__ import annotations

from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))

import hashlib
import hmac
import os
import time
import uuid

from tests.integration.support import (
    admin_login,
    create_product,
    create_flash_sale,
    expect_code,
    user_login,
    http,
    order_result,
    submit_order,
    wait_api,
    wait_order,
)


def main():
    wait_api()
    print("[1/10] API ready")

    admin_access_token = admin_login()
    print("[2/10] admin JWT OK")

    suffix = str(int(time.time() * 1000))
    pid = create_product(admin_access_token, "flashsale-smoke-product-" + suffix, 3, 199)
    sid = create_flash_sale(admin_access_token, "flashsale-smoke-sale-" + suffix, pid, 2, 99)
    print(f"[3/10] isolated product/flash sale created: product={pid}, flash_sale={sid}")

    user_access_token = user_login()
    print("[4/10] front JWT OK")

    unauthorized = submit_order("", sid, "unauthorized-" + suffix)
    if int(unauthorized.get("_http_status", 0)) != 401:
        raise RuntimeError(f"submit without JWT should be HTTP 401: {unauthorized}")
    print("[5/10] protected write endpoint rejects missing JWT")

    submit = submit_order(user_access_token, sid, "smoke-" + suffix)
    if int(submit.get("code", -1)) not in (200, 202):
        raise RuntimeError(f"submit failed: {submit}")
    order = wait_order(user_access_token, sid)
    order_id = order["order_id"]
    print("[6/10] Redis -> RabbitMQ -> MySQL order OK", order_id)

    pay1 = expect_code(http("POST", "/api/v1/payments", {"order_id": order_id}, user_access_token), label="payment create")
    pay2 = expect_code(http("POST", "/api/v1/payments", {"order_id": order_id}, user_access_token), label="duplicate payment create")
    if pay1.get("payment_id") != pay2.get("payment_id"):
        raise RuntimeError("duplicate payment creation returned different payment IDs")
    print("[7/10] payment creation is idempotent")

    unsigned = http("POST", "/api/v1/payments/callback", {
        "payment_id": pay1["payment_id"],
        "provider_transaction_id": "unsigned-" + suffix,
        "timestamp": str(int(time.time())),
        "signature": "00",
    })
    if int(unsigned.get("_http_status", 0)) != 401:
        raise RuntimeError(f"unsigned/tampered callback should be rejected: {unsigned}")
    print("[8/10] external payment callback requires valid HMAC")

    secret = os.getenv("PAYMENT_CALLBACK_SECRET", "")
    if not secret and Path(".env").exists():
        for line in Path(".env").read_text(encoding="utf-8").splitlines():
            if line.startswith("PAYMENT_CALLBACK_SECRET="):
                secret = line.split("=", 1)[1].strip()
                break
    if not secret:
        secret = "change-me-payment-callback-secret-with-32-plus-characters"

    trade_id = "smoke-trade-" + str(uuid.uuid4())
    timestamp = str(int(time.time()))
    canonical = f"{pay1['payment_id']}\n{trade_id}\n{timestamp}".encode()
    signature = hmac.new(secret.encode(), canonical, hashlib.sha256).hexdigest()
    callback_body = {
        "payment_id": pay1["payment_id"],
        "provider_transaction_id": trade_id,
        "timestamp": timestamp,
        "signature": signature,
    }
    paid = expect_code(http("POST", "/api/v1/payments/callback", callback_body), label="signed payment callback")
    paid_again = expect_code(http("POST", "/api/v1/payments/callback", callback_body), label="duplicate signed payment callback")
    if paid_again.get("code") != 200:
        raise RuntimeError("duplicate signed payment callback is not idempotent")
    print("[9/10] valid HMAC callback + duplicate callback idempotency OK")

    result = expect_code(order_result(user_access_token, sid), label="order result")
    if result.get("order_id") != order_id or result.get("status") != "PAID":
        raise RuntimeError(f"paid state mismatch: {result}")
    duplicate = submit_order(user_access_token, sid, "smoke-duplicate-" + suffix)
    if int(duplicate.get("code", -1)) not in (200, 202):
        raise RuntimeError(f"duplicate submit returned unexpected result: {duplicate}")
    same = expect_code(order_result(user_access_token, sid), label="duplicate result")
    if same.get("order_id") != order_id:
        raise RuntimeError("duplicate submit exposed a different order")
    print("[10/10] order state and duplicate submit are stable")
    print("FLASHSALE SMOKE TEST PASSED")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        print("FLASHSALE SMOKE TEST FAILED:", exc, file=sys.stderr)
        sys.exit(1)
