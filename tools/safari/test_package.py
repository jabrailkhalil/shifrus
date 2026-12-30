import json
import re
import unittest

from package import convert, SRC, REQUESTS


def block(**overrides):
    return {"action": {"type": "block"}, "condition": {
        "requestDomains": ["ads.example"], "domainType": "thirdParty",
        "resourceTypes": sorted(REQUESTS), **overrides}}


class Rules(unittest.TestCase):
    def test_domain_boundaries(self):
        condition = convert([block(excludedInitiatorDomains=["shop.example"])])[0]["trigger"]
        self.assertEqual(condition["unless-domain"], ["*shop.example"])
        match = re.compile(condition["url-filter"]).match
        for url in ["https://ads.example/banner", "http://a.b.ads.example:8080/photo"]:
            self.assertTrue(match(url))
        for url in ["https://notads.example/", "https://ads.example.net/", "https://ads.example@shop.example/",
                    "https://shop.example/ads.example/", "https://shop.example/?next=https://ads.example/"]:
            self.assertFalse(match(url))

    def test_reject_broader_rules(self):
        for rule in [block(domainType="firstParty"), block(resourceTypes=["document"]),
                     block(requestDomains=["*.example"]), block(excludedRequestDomains=["safe.ads.example"]),
                     block(urlFilter="unsafe"), block(excludedRequestDomains=["example"])]:
            with self.assertRaises(ValueError):
                convert([rule])

    def test_sources(self):
        for name, count, exceptions in [("easy", 52712, 2), ("ru", 7531, 0),
                                        ("privacy", 6437, 2), ("away", 4167, 0)]:
            source = json.loads((SRC / f"ads-{name}.json").read_text(encoding="utf-8"))
            rules = convert(source)
            self.assertEqual(len(rules), count + exceptions)
            for i, rule in enumerate(rules):
                trigger = rule["trigger"]
                self.assertEqual(trigger["load-type"], ["third-party"])
                self.assertTrue(set(trigger["resource-type"]) <= {"script", "image", "raw"})
                self.assertEqual(rule["action"]["type"], "block" if i < count else "ignore-previous-rules")
            for rule in source:
                if rule["action"]["type"] == "allow":
                    rule["condition"]["requestDomains"] = ["other.example"]
                    with self.assertRaises(ValueError):
                        convert([block(), rule])


if __name__ == "__main__":
    unittest.main()
