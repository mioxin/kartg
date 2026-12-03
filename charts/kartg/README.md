# kartg Helm chart

This chart deliberately runs one application replica because the application uses SQLite on a single RWO PVC.

Create a Secret outside the chart or provide an existing Secret:

```bash
kubectl -n kartg create secret generic kartg-secrets \
  --from-literal=JWT_SECRET="$(openssl rand -base64 32)" \
  --from-literal=ADMIN_PASSWORD="replace-me"
```

Install:

```bash
helm upgrade --install kartg ./charts/kartg \
  --namespace kartg --create-namespace \
  --set secret.existingSecret=kartg-secrets \
  --set image.repository=ghcr.io/example/kartg \
  --set image.digest=sha256:replace-me \
  --atomic --timeout 10m
```

Do not use inline `--set secret.jwtSecret`; production secrets must remain outside version control.
