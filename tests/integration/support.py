#!/usr/bin/env python3
from __future__ import annotations

import json
import os
import subprocess
import time
import urllib.error
import urllib.request
from datetime import datetime, timedelta

BASE = os.getenv("FLASHSALE_API", "http://127.0.0.1:8081").rstrip("/")
COMPOSE = ["docker", "compose", "-f", "deploy/docker-compose.yml"]


def http(method: str, path: str, data=None, token: str | None = None, timeout: int = 15):
    headers = {"Accept": "application/json"}
    body = None
    if data is not None:
        body = json.dumps(data).encode("utf-8")
        headers["Content-Type"] = "application/json"
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(BASE + path, data=body, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8")
            status = resp.status
    except urllib.error.HTTPError as exc:
        raw = exc.read().decode("utf-8", errors="replace")
        status = exc.code
    try:
        obj = json.loads(raw)
    except json.JSONDecodeError:
        obj = {"code": status, "msg": raw[:500]}
    obj["_http_status"] = status
    return obj


def expect_code(obj, expected=200, label="request"):
    if int(obj.get("code", -1)) != expected:
        raise RuntimeError(f"{label} failed: {obj}")
    return obj


def wait_api(seconds: int = 120):
    deadline = time.time() + seconds
    while time.time() < deadline:
        try:
            result = http("GET", "/readyz", timeout=3)
            if int(result.get("code", -1)) == 200:
                return
        except Exception:
            pass
        time.sleep(2)
    raise RuntimeError("API did not become ready")


def admin_login():
    obj = expect_code(http("POST", "/api/v1/admin/auth/login", {"username": os.getenv("FLASHSALE_ADMIN_USERNAME", "admin"), "password": os.getenv("FLASHSALE_ADMIN_PASSWORD", "change-me-admin-2026!")}), label="admin login")
    return obj["token"]


def user_login(email="demo@example.com", password=None):
    password = password or os.getenv("FLASHSALE_DEMO_PASSWORD", "change-me-user-2026!")
    obj = expect_code(http("POST", "/api/v1/auth/login", {"email": email, "password": password}), label="front login")
    return obj["token"]


def _run_process(
    command: list[str],
    *,
    input_text: str | None = None,
):
    return subprocess.run(
        command,
        input=input_text,
        text=True,
        encoding="utf-8",
        errors="replace",
        capture_output=True,
    )


def mysql(sql: str) -> str:
    cmd = COMPOSE + [
        "exec",
        "-T",
        "mysql",
        "bash",
        "-lc",
        'MYSQL_PWD="$MYSQL_PASSWORD" mysql -u"$MYSQL_USER" flashsale -N -B',
    ]

    proc = _run_process(
        cmd,
        input_text=sql,
    )

    if proc.returncode:
        raise RuntimeError(
            proc.stderr or proc.stdout
        )

    return (proc.stdout or "").strip()


def compose(
    *args: str,
    check: bool = True,
):
    proc = _run_process(
        COMPOSE + list(args)
    )

    if check and proc.returncode:
        raise RuntimeError(
            proc.stderr or proc.stdout
        )

    return proc


def redis_cli(
    *args: str,
) -> str:
    command = (
        COMPOSE
        + [
            "exec",
            "-T",
            "redis",
            "redis-cli",
        ]
        + list(args)
    )

    proc = _run_process(
        command
    )

    if proc.returncode:
        raise RuntimeError(
            proc.stderr or proc.stdout
        )

    return (proc.stdout or "").strip()


def wait_service_healthy(service: str, seconds: int = 120):
    deadline = time.time() + seconds
    while time.time() < deadline:
        proc = compose("ps", "--format", "json", service, check=False)
        raw = (proc.stdout or "").strip()
        if proc.returncode == 0 and raw:
            rows = []
            try:
                parsed = json.loads(raw)
                rows = parsed if isinstance(parsed, list) else [parsed]
            except json.JSONDecodeError:
                for line in raw.splitlines():
                    try:
                        rows.append(json.loads(line))
                    except json.JSONDecodeError:
                        pass
            if any(isinstance(row, dict) and (row.get("Health") == "healthy" or (not row.get("Health") and row.get("State") == "running")) for row in rows):
                return
            if not rows and ("running" in raw.lower() or "healthy" in raw.lower()):
                return
        time.sleep(2)
    raise RuntimeError(f"service {service} did not become healthy")


def format_local(value: datetime) -> str:
    return value.strftime("%Y-%m-%d %H:%M:%S")


def create_product(admin_access_token: str, name: str, stock: int, price: float = 100.0):
    expect_code(http("POST", "/api/v1/admin/products", {
        "name": name, "price": price, "stock_quantity": stock, "unit": "piece", "image_url": "", "description": "integration verification",
    }, admin_access_token), label="product add")
    products = expect_code(http("GET", "/api/v1/products?page=1&page_size=100"), label="product list")
    product = next((item for item in products.get("products", []) if item.get("name") == name), None)
    if not product:
        raise RuntimeError("created product not found")
    return int(product["id"])


def create_flash_sale(admin_access_token: str, name: str, product_id: int, stock: int, price: float = 50.0):
    now = datetime.now()
    expect_code(http("POST", "/api/v1/admin/flash-sales", {
        "name": name,
        "price": price,
        "stock_quantity": stock,
        "product_id": product_id,
        "start_time": format_local(now - timedelta(minutes=1)),
        "end_time": format_local(now + timedelta(hours=2)),
    }, admin_access_token), label="flash sale add")
    flash_sales = expect_code(http("GET", "/api/v1/admin/flash-sales?page=1&page_size=100", token=admin_access_token), label="flash sale list")
    item = next((x for x in flash_sales.get("flash_sales", []) if x.get("name") == name), None)
    if not item:
        raise RuntimeError("created flash sale not found")
    return int(item["id"])


def submit_order(token: str, flash_sale_id: int, idempotency_key: str):
    return http("POST", "/api/v1/flash-sales/orders", {"flash_sale_id": flash_sale_id, "idempotency_key": idempotency_key}, token)


def order_result(token: str, flash_sale_id: int):
    return http("GET", f"/api/v1/flash-sales/orders/result?flash_sale_id={flash_sale_id}", token=token)


def wait_order(token: str, flash_sale_id: int, seconds: int = 60):
    deadline = time.time() + seconds
    last = None
    while time.time() < deadline:
        last = order_result(token, flash_sale_id)
        if last.get("order_id"):
            return last
        if last.get("status") in {"FAILED", "SOLD_OUT"}:
            raise RuntimeError(f"order terminal failure: {last}")
        time.sleep(0.5)
    raise RuntimeError(f"order did not complete: last={last}")


def wait_sql_int(sql: str, expected_min: int = 1, seconds: int = 60):
    deadline = time.time() + seconds
    last = 0
    while time.time() < deadline:
        text = mysql(sql)
        last = int(text or "0")
        if last >= expected_min:
            return last
        time.sleep(1)
    raise RuntimeError(f"SQL condition timed out; last={last}; sql={sql}")
