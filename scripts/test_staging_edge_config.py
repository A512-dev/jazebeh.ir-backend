import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


class StagingEdgeConfigTests(unittest.TestCase):
    def test_click_rate_scheduler_has_one_owner(self):
        beta = (ROOT / "docker-compose.beta.yml").read_text()
        staging = (ROOT / "docker-compose.staging.yml").read_text()
        api = beta.split("  app-beta:\n", 1)[1].split("\n  pgadmin-beta:", 1)[0]
        worker = staging.split("  campaign-scheduler-beta:\n", 1)[1].split(
            "\n  pgadmin-beta:", 1
        )[0]
        self.assertIn("CLICK_RATE_SCHEDULER_ENABLED: ${CLICK_RATE_SCHEDULER_ENABLED:-true}", api)
        self.assertIn('CLICK_RATE_SCHEDULER_ENABLED: "false"', worker)

    def test_scheduler_metrics_and_mock_network_isolation(self):
        compose = (ROOT / "docker-compose.staging.yml").read_text()
        self.assertIn("yamata-network-beta:\n    internal: true", compose)
        self.assertIn("pgadmin-edge-network-beta:\n    internal: true", compose)
        self.assertIn('METRICS_ENABLED: "true"', compose)
        self.assertIn('METRICS_PORT: "9091"', compose)

        prometheus = (ROOT / "docker/prometheus_staging.yml").read_text()
        self.assertIn("yamata_campaign_scheduler", prometheus)
        self.assertIn("campaign-scheduler-beta:9091", prometheus)

    def test_path_specific_limits_and_vendor_headers(self):
        template = (
            ROOT / "docker/nginx/sites-available/staging.conf.template"
        ).read_text()
        for fragment in (
            "location ^~ /api/v1/auth/ { limit_req zone=auth",
            "location ^~ /api/v1/admin/auth/ { limit_req zone=auth",
            "location ~ ^/api/ { limit_req zone=api",
            "location ^~ /grafana/ { limit_req zone=grafana",
            "location ^~ /pgadmin/ { return 404; }",
        ):
            self.assertIn(fragment, template)
        for location in ("/grafana/", "/sentry/"):
            line = next(
                line
                for line in template.splitlines()
                if f"location ^~ {location}" in line
            )
            self.assertIn("include /etc/nginx/staging-vendor-security.conf", line)
            self.assertNotIn("proxy_pass_header Content-Security-Policy", line)

    def test_campaign_test_send_has_route_specific_timeout(self):
        marker = "location ~ ^/api/v1/campaigns/[^/]+/test-send$"
        general_campaign = "location ~ ^/api/v1/campaigns/[^/]+$"
        templates = (
            "docker/nginx/sites-available/yamata-beta.conf",
            "docker/nginx/sites-available/staging.conf.template",
        )
        for relative in templates:
            template = (ROOT / relative).read_text()
            self.assertIn(marker, template)
            block = template.split(marker, 1)[1].split("location ", 1)[0]
            self.assertIn("proxy_send_timeout 300s;", block)
            self.assertIn("proxy_read_timeout 300s;", block)
            self.assertLess(
                template.index(marker),
                template.index(general_campaign),
                f"{relative} must evaluate the test-send route before the "
                "shorter general campaign timeout",
            )

    def test_pgadmin_proxy_uses_vendor_csp_and_common_headers(self):
        template = (
            ROOT / "docker/nginx/sites-available/staging-pgadmin.conf.template"
        ).read_text()
        self.assertIn("include /etc/nginx/staging-vendor-security.conf", template)
        snippet = (ROOT / "docker/nginx/staging-vendor-security.conf").read_text()
        self.assertIn("$upstream_http_content_security_policy", snippet)
        for header in (
            "Strict-Transport-Security",
            "X-Frame-Options",
            "X-Content-Type-Options",
        ):
            self.assertIn(header, snippet)


if __name__ == "__main__":
    unittest.main()
