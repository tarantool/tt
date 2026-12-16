import socket
import ssl
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

with patch.object(sys, "path", [str(Path(__file__).resolve().parents[1] / "test"), *sys.path]):
    import external_service as external

ZONE = 'failed to send API request: Post "https://www.tarantool.io/en/accounts/customer_zone/api"'
RWS = "https://rws.tarantool.org/release/series-3/linux-deb/dists/static/main/binary-amd64/Packages"
ROCKS = "Warning: Failed searching manifest: Failed downloading http://rocks.tarantool.org/manifest"


class ServiceTest(unittest.TestCase):
    def test_only_confirm_a_repeated_failure_of_the_same_service(self):
        for service, diagnostic in (
            ("customer-zone", f"{ZONE}: dial tcp 127.0.0.1:443: i/o timeout"),
            ("customer-zone", f"{ZONE}: read tcp: read: connection reset by peer"),
            ("customer-zone", "customer-zone: tarantool.io request failed with status 503"),
            ("rws", f'fetch Tarantool package index {RWS}: send request: Get "{RWS}": i/o timeout'),
            ("rws", f"fetch Tarantool package index {RWS}: HTTP 503 Service Unavailable"),
            ("rocks", ROCKS),
        ):
            with self.subTest(diagnostic=diagnostic), patch.object(external, "probe") as probe:
                probe.return_value = "timeout"
                check = external.OutageCheck()
                self.assertIsNone(check.confirm(service, diagnostic, 1))
                probe.assert_not_called()
                self.assertEqual(check.confirm(service, diagnostic, 2), f"{service}: timeout")
                probe.assert_called_once()
                probe.return_value = None
                self.assertIsNone(check.confirm(service, diagnostic, 2))

    def test_unrelated_failures_do_not_probe(self):
        with patch.object(external, "probe") as probe:
            check = external.OutageCheck()
            self.assertIsNone(check.confirm("rocks", ROCKS, 2))
            for service, diagnostic in (
                ("customer-zone", "customer-zone: tarantool.io request failed with status 401"),
                ("customer-zone", f"{ZONE}: certificate verification failed"),
                ("customer-zone", "failed to parse API response: i/o timeout"),
                ("rws", f"fetch Tarantool package index {RWS}: HTTP 403 Forbidden"),
                ("rws", f"{RWS}: bad checksum"),
                ("rws", f"{RWS}.invalid: i/o timeout"),
                ("rocks", f"{ROCKS} - HTTP 403 Forbidden"),
                ("rocks", "No results matching query"),
                ("rocks", f"{ROCKS}\nError: Build failed"),
                ("rocks", f"{ROCKS}.invalid"),
            ):
                for attempt in (1, 2):
                    self.assertIsNone(check.confirm(service, diagnostic, attempt))
            probe.assert_not_called()

    def test_probe_does_not_follow_redirects_or_treat_auth_as_an_outage(self):
        with patch.object(external.http.client, "HTTPSConnection") as connect:
            conn = connect.return_value
            for status in (200, 302, 401, 403, 404, 429):
                conn.getresponse.return_value.status = status
                self.assertIsNone(external.probe(RWS))
            conn.getresponse.return_value.status = 503
            self.assertEqual(external.probe(RWS), "HTTP 503")
            conn.request.side_effect = ssl.SSLCertVerificationError()
            self.assertIsNone(external.probe(RWS))
            conn.request.side_effect = socket.timeout()
            self.assertEqual(external.probe(RWS), "timeout")
            conn.request.side_effect = ConnectionResetError()
            self.assertEqual(external.probe(RWS), "connection reset")
            conn.close.assert_called()

    def test_customer_zone_probe_uses_no_credentials(self):
        with patch.object(external.http.client, "HTTPSConnection") as connect:
            conn = connect.return_value
            conn.getresponse.return_value.status = 401
            self.assertIsNone(external.probe(external.CUSTOMER_ZONE))
            conn.request.assert_called_once_with(
                "POST",
                "/en/accounts/customer_zone/api",
                b"{}",
                {"Content-Type": "application/json"},
            )
