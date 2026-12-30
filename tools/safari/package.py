"""Generate sandboxed Safari content blocker resources from bundled static data."""
import json
import plistlib
from pathlib import Path
import re
import sys

SRC = Path(__file__).resolve().parents[2] / "extension" / "src"
NAMES = {"easy": "EasyList", "ru": "RU AdList", "privacy": "EasyPrivacy", "away": "AdAway"}
ORIGIN = r"^https?://([^/]+\.)?"
EXCEPTIONS = {
    "||pubads.g.doubleclick.net/ssai/": (r"pubads\.g\.doubleclick\.net/ssai/", ["script", "image", "raw"]),
    "||amazon-adsystem.com/widgets/q?": (r"amazon-adsystem\.com/widgets/q\?", ["image"]),
    "||mc.yandex.ru/metrika/informer.js": (r"mc\.yandex\.ru/metrika/informer\.js", ["script", "image", "raw"]),
    "||mc.yandex.ru/search/site/": (r"mc\.yandex\.ru/search/site/", ["script", "image", "raw"]),
}
REQUESTS = {"script", "image", "xmlhttprequest", "ping", "sub_frame"}


def convert(items):
    results, exceptions = [], []
    for rule in items:
        c = rule["condition"]
        if c["domainType"] != "thirdParty":
            raise ValueError("unscoped rule")
        # A Safari document rule could intercept a navigation. Leave documents,
        # frames, fonts and media alone. Restrict exceptions to this list.
        if rule["action"]["type"] == "allow":
            pattern = c["urlFilter"]
            if pattern not in EXCEPTIONS or set(c) != {
                "urlFilter", "domainType", "requestDomains", "resourceTypes"
            } or c["requestDomains"] != [pattern[2:].split("/")[0]]:
                raise ValueError("review changed exception")
            suffix, kinds = EXCEPTIONS[pattern]
            if set(c["resourceTypes"]) != ({"image"} if kinds == ["image"] else REQUESTS):
                raise ValueError("review exception types")
            exceptions.append({"trigger": {"url-filter": ORIGIN + suffix,
                                            "load-type": ["third-party"], "resource-type": kinds},
                               "action": {"type": "ignore-previous-rules"}})
            continue
        if rule["action"]["type"] != "block" or set(c) - {
            "domainType", "resourceTypes", "requestDomains", "excludedRequestDomains",
            "excludedInitiatorDomains"
        } or set(c["resourceTypes"]) != REQUESTS:
            raise ValueError("review changed request scope")
        for domain in c["requestDomains"]:
            if not re.fullmatch(r"[a-z0-9-]+(?:\.[a-z0-9-]+)+", domain):
                raise ValueError("invalid server")
            for safe in c.get("excludedRequestDomains", []):
                if ("." + domain).endswith("." + safe) or ("." + safe).endswith("." + domain):
                    raise ValueError("protected server")
            trigger = {"url-filter": ORIGIN + domain.replace(".", r"\.") + "[/:]",
                       "load-type": ["third-party"], "resource-type": ["script", "image", "raw"]}
            if c.get("excludedInitiatorDomains"):
                trigger["unless-domain"] = ["*" + site for site in c["excludedInitiatorDomains"]]
            results.append({"trigger": trigger, "action": {"type": "block"}})
    if not results or len(results) + len(exceptions) > 100000:
        raise ValueError("review count")
    return results + exceptions


def package(key, dest, version):
    name = NAMES[key]
    rules = convert(json.loads((SRC / ("ads-" + key + ".json")).read_text(encoding="utf-8")))
    info = {
        "CFBundleIdentifier": "dev.clickn.shifrus." + key,
        "CFBundleName": "Shifrus " + name,
        "CFBundleDisplayName": "Shifrus · " + name,
        "CFBundleExecutable": "ShifrusBlocker",
        "CFBundlePackageType": "XPC!",
        "CFBundleInfoDictionaryVersion": "6.0",
        "CFBundleVersion": version,
        "CFBundleShortVersionString": version,
        "LSMinimumSystemVersion": "12.0",
        "NSHumanReadableDescription": "Filter third-party requests using the local " + name + " domain list.",
        "NSExtension": {"NSExtensionPointIdentifier": "com.apple.Safari.content-blocker",
                        "NSExtensionPrincipalClass": "ShifrusRules"}
    }
    res = dest / "Resources"
    res.mkdir(parents=True, exist_ok=True)
    (dest / "Info.plist").write_bytes(plistlib.dumps(info))
    (res / "blockerList.json").write_text(json.dumps(rules, separators=(",", ":")), encoding="utf-8")
    (res / "NOTICE-Ads.txt").write_bytes((SRC / "NOTICE-Ads.txt").read_bytes())
    print(name, len(rules), "Safari rules")


if __name__ == "__main__":
    package(sys.argv[1], Path(sys.argv[2]), sys.argv[3])
