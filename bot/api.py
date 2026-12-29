"""HTTP client for the MTProxy Panel /bot/api endpoints."""

from __future__ import annotations

import time
from typing import Any

import aiohttp
from config import cfg


class PanelAPIError(Exception):
    """Error returned by the MTProxy Panel API."""

    def __init__(self, status: int, detail: str) -> None:
        self.status = status
        self.detail = detail
        super().__init__(detail)


class PanelAPI:
    def __init__(
        self,
        base_url: str | None = None,
        secret: str | None = None,
        timeout_seconds: float = 15.0,
    ) -> None:
        self._base = (base_url if base_url is not None else cfg.panel_url).rstrip("/")
        self._secret = secret if secret is not None else cfg.panel_secret
        self._timeout = aiohttp.ClientTimeout(total=timeout_seconds)
        self._session: aiohttp.ClientSession | None = None

    @property
    def _headers(self) -> dict[str, str]:
        return {"X-Bot-Token": self._secret}

    async def _get_session(self) -> aiohttp.ClientSession:
        if self._session is None or self._session.closed:
            self._session = aiohttp.ClientSession(
                timeout=self._timeout,
                headers=self._headers,
            )
        return self._session

    async def close(self) -> None:
        if self._session is not None and not self._session.closed:
            await self._session.close()
        self._session = None

    async def _request(self, method: str, path: str, json: dict[str, Any] | None = None) -> Any:
        session = await self._get_session()
        async with session.request(method, f"{self._base}{path}", json=json) as r:
            if r.status >= 400:
                detail = f"HTTP {r.status}"
                try:
                    data = await r.json(content_type=None)
                    if isinstance(data, dict) and data.get("detail"):
                        detail = str(data["detail"])
                except Exception:
                    text = (await r.text()).strip()
                    if text:
                        detail = text[:200]
                raise PanelAPIError(r.status, detail)
            return await r.json()

    async def _get(self, path: str) -> Any:
        return await self._request("GET", path)

    async def _post(self, path: str, json: dict[str, Any] | None = None) -> dict[str, Any]:
        return await self._request("POST", path, json=json)

    async def _put(self, path: str, json: dict[str, Any] | None = None) -> dict[str, Any]:
        return await self._request("PUT", path, json=json)

    async def _delete(self, path: str) -> dict[str, Any]:
        return await self._request("DELETE", path)

    # --- Proxies ---

    async def list_proxies(self) -> list[dict[str, Any]]:
        return await self._get("/bot/api/proxies")

    async def start_proxy(self, proxy_id: int) -> dict[str, Any]:
        return await self._post(f"/bot/api/proxies/{proxy_id}/start")

    async def stop_proxy(self, proxy_id: int) -> dict[str, Any]:
        return await self._post(f"/bot/api/proxies/{proxy_id}/stop")

    async def restart_proxy(self, proxy_id: int) -> dict[str, Any]:
        return await self._post(f"/bot/api/proxies/{proxy_id}/restart")

    # --- Clients ---

    async def list_clients(self, proxy_id: int) -> list[dict[str, Any]]:
        return await self._get(f"/bot/api/proxies/{proxy_id}/clients")

    async def create_client(
        self, proxy_id: int, name: str, traffic_limit: int = 0, expiry_days: int = 0
    ) -> dict[str, Any]:
        payload: dict[str, Any] = {"name": name}
        if traffic_limit > 0:
            payload["traffic_limit"] = traffic_limit
        if expiry_days > 0:
            payload["expiry_time"] = int(time.time()) + expiry_days * 86400
        return await self._post(f"/bot/api/proxies/{proxy_id}/clients", json=payload)

    async def update_client(self, proxy_id: int, client_id: int, **fields: Any) -> dict[str, Any]:
        return await self._put(
            f"/bot/api/proxies/{proxy_id}/clients/{client_id}", json=fields
        )

    async def delete_client(self, proxy_id: int, client_id: int) -> dict[str, Any]:
        return await self._delete(f"/bot/api/proxies/{proxy_id}/clients/{client_id}")

    async def reset_traffic(self, proxy_id: int, client_id: int) -> dict[str, Any]:
        return await self._post(
            f"/bot/api/proxies/{proxy_id}/clients/{client_id}/reset-traffic"
        )

    # --- Settings ---

    async def get_settings(self) -> dict[str, str]:
        return await self._get("/bot/api/settings")


panel = PanelAPI()
