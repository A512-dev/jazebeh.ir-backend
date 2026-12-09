import base64
import hashlib
import re
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parent.parent


class PaymentCallbackCSPTests(unittest.TestCase):
    def test_edge_policy_allows_each_template_block(self):
        config = (ROOT / "docker/nginx/nginx.conf").read_text()
        policy = re.search(r'default "(default-src .*?)";', config).group(1)
        directives = {
            parts[0]: parts[1:]
            for directive in policy.split(";")
            if (parts := directive.split())
        }
        for name in ("payment_success.html", "payment_failure.html",
                     "payment_success_fa.html", "payment_failure_fa.html"):
            template = (ROOT / "templates" / name).read_text()
            for tag, directive in (("style", "style-src"), ("script", "script-src")):
                blocks = re.findall(rf"<{tag}>(.*?)</{tag}>", template, re.DOTALL)
                self.assertTrue(blocks, f"{name} has no {tag} block")
                for block in blocks:
                    digest = base64.b64encode(hashlib.sha256(block.encode()).digest()).decode()
                    self.assertIn(f"'sha256-{digest}'", directives[directive], name)


if __name__ == "__main__":
    unittest.main()
