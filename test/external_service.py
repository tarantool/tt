"""Confirm a failed tt request independently, without credentials or redirects."""

import http.client
import re
from urllib.parse import urlsplit

CUSTOMER_ZONE = "https://www.tarantool.io/en/accounts/customer_zone/api"
INDEX = "https://rws.tarantool.org/release/series-3/linux-deb/dists/static/main/binary-{}/Packages"
MANIFEST = "http://rocks.tarantool.org/manifest"
TRANSPORT = re.compile(r"i/o timeout|connection reset by peer|context deadline exceeded")


def failed_endpoint(service, output):
    # Never use a URL supplied by the process under test as a probe target.
    if re.search(r"(?:HTTP|status) 4\d\d\b|certificate|panic:", output, re.I):
        return None
    if service == "rocks":
        # LuaRocks reports a manifest outage as an empty search. An unrelated
        # build error after the same warning must still fail the test.
        if re.search(r"^Error: (?!No results matching query)", output, re.MULTILINE):
            return None
        warning = f"Failed searching manifest: Failed downloading {MANIFEST}"
        return MANIFEST if re.search(re.escape(warning) + r"(?:\s|$)", output) else None
    for line in output.splitlines():
        if service == "customer-zone":
            if f'Post "{CUSTOMER_ZONE}":' in line and TRANSPORT.search(line):
                return CUSTOMER_ZONE
            if re.search(r"customer-zone: tarantool\.io request failed with status 5\d\d\b", line):
                return CUSTOMER_ZONE
        elif service == "rws":
            for arch in ("amd64", "arm64"):
                url = INDEX.format(arch)
                if f'Get "{url}":' in line and TRANSPORT.search(line):
                    return url
                if f"fetch Tarantool package index {url}: HTTP 5" in line:
                    return url
    return None


def probe(url):
    target = urlsplit(url)
    client = http.client.HTTPSConnection if target.scheme == "https" else http.client.HTTPConnection
    conn = client(target.hostname, timeout=10)
    try:
        if url == CUSTOMER_ZONE:
            conn.request("POST", target.path, b"{}", {"Content-Type": "application/json"})
        else:
            conn.request("GET", target.path)
        status = conn.getresponse().status
        if 500 <= status < 600:
            return f"HTTP {status}"
    except TimeoutError:
        return "timeout"
    except ConnectionResetError:
        return "connection reset"
    except (OSError, http.client.HTTPException):
        # A local TLS or protocol error is not proof of an outage.
        return None
    finally:
        conn.close()
    return None


class OutageCheck:
    def __init__(self):
        self.first = None

    def confirm(self, service, output, attempt):
        endpoint = failed_endpoint(service, output)
        if attempt == 1:
            self.first = endpoint
        elif endpoint and endpoint == self.first:
            reason = probe(endpoint)
            if reason:
                return f"{service}: {reason}"
        return None
