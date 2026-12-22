"""Render monitoring modes locally with Helm and PyYAML. Run from the repo root."""
import subprocess
import unittest

import yaml


def render(*settings):
    args = ["helm", "template", "test", "./charts/kartg"]
    for value in ("secret.existingSecret=kartg-secrets", "image.repository=ghcr.io/example/kartg",
                  "image.digest=sha256:" + "0" * 64, "ingress.enabled=true", "ingress.host=test.example",
                  "service.type=LoadBalancer", *settings):
        args.extend(["--set", value])
    return list(yaml.safe_load_all(subprocess.check_output(args)))


class Monitoring(unittest.TestCase):
    def test_defaults(self):
        docs = render("monitoring.enabled=true")
        rules = next(d["spec"] for d in docs if d["kind"] == "NetworkPolicy")
        self.assertEqual(rules["ingress"][1], {
            "ports": [{"port": 9090, "protocol": "TCP"}],
            "from": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "monitoring"}},
                      "podSelector": {"matchLabels": {"app.kubernetes.io/name": "prometheus"}}}]})

    def test_modes(self):
        for enabled, operator in [(False, True), (True, False), (True, True)]:
            for policy in [False, True]:
                with self.subTest(enabled=enabled, operator=operator, policy=policy):
                    self.check_mode(enabled, operator, policy)

    def check_mode(self, enabled, operator, policy):
        docs = render(f"monitoring.enabled={str(enabled).lower()}",
                      f"monitoring.serviceMonitor.enabled={str(operator).lower()}",
                      f"networkPolicy.enabled={str(policy).lower()}", "monitoring.port=9191",
                      "monitoring.serviceMonitor.interval=47s", "monitoring.serviceMonitor.scrapeTimeout=13s",
                      "monitoring.serviceMonitor.labels.release=stack", "monitoring.serviceMonitor.annotations.owner=ops",
                      "monitoring.namespaceSelector.team=ops", "monitoring.podSelector.role=scraper")

        def objects(kind):
            return [d for d in docs if d["kind"] == kind]

        pod = objects("Deployment")[0]["spec"]["template"]
        container = pod["spec"]["containers"][0]
        annotations = pod["metadata"].get("annotations", {})
        self.assertEqual(annotations, {"prometheus.io/scrape": "true", "prometheus.io/port": "9191",
                                       "prometheus.io/path": "/metrics"} if enabled and not operator else {})
        env = {e["name"]: e.get("value") for e in container["env"]}
        self.assertEqual(env["METRICS_ADDR"], ":9191" if enabled else "")
        ports = {p["name"]: p["containerPort"] for p in container["ports"]}
        self.assertEqual(ports, {"http": 8080, "metrics": 9191} if enabled else {"http": 8080})
        services = objects("Service")
        self.assertEqual(len(services), 1 + enabled)
        public = next(s for s in services if s["spec"]["type"] == "LoadBalancer")
        self.assertEqual([p["targetPort"] for p in public["spec"]["ports"]], ["http"])
        paths = objects("Ingress")[0]["spec"]["rules"][0]["http"]["paths"]
        self.assertEqual([p["backend"]["service"] for p in paths],
                         [{"name": public["metadata"]["name"], "port": {"number": 80}}])
        policies = objects("NetworkPolicy")
        self.assertEqual(len(policies), int(enabled or policy))
        monitors = objects("ServiceMonitor")
        self.assertEqual(len(monitors), int(enabled and operator))
        if not enabled:
            return
        private = next(s for s in services if s["spec"]["type"] == "ClusterIP")
        self.assertEqual(private["spec"]["ports"], [{"name": "metrics", "targetPort": "metrics",
                                                    "protocol": "TCP", "port": 9191}])
        self.assertEqual(private["spec"]["selector"], pod["metadata"]["labels"])
        rules = policies[0]["spec"]
        self.assertEqual(rules["podSelector"]["matchLabels"], pod["metadata"]["labels"])
        self.assertEqual(rules["policyTypes"], ["Ingress", "Egress"] if policy else ["Ingress"])
        self.assertEqual(rules["ingress"], [
            {"ports": [{"port": 8080, "protocol": "TCP"}]},
            {"ports": [{"port": 9191, "protocol": "TCP"}], "from": [{
                "namespaceSelector": {"matchLabels": {"team": "ops"}},
                "podSelector": {"matchLabels": {"role": "scraper"}}}]}])
        if operator:
            monitor = monitors[0]
            self.assertEqual(monitor["metadata"]["labels"]["release"], "stack")
            self.assertEqual(monitor["metadata"]["annotations"]["owner"], "ops")
            labels = monitor["spec"]["selector"]["matchLabels"]
            self.assertEqual([s for s in services if labels.items() <= s["metadata"]["labels"].items()], [private])
            self.assertEqual(monitor["spec"]["endpoints"], [
                {"port": "metrics", "path": "/metrics", "interval": "47s", "scrapeTimeout": "13s"}])


if __name__ == "__main__":
    unittest.main()
