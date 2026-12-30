# Grafana and Prometheus

[Home](../README.md) · [Outage exercise](../labs/README.md) · [Recovery](../docs/runbook.md)

Run `bash lab.sh dashboards` from the repository root. It forwards the Grafana Service to **127.0.0.1 only**. Open [Grafana](http://127.0.0.1:13000) on the same machine. Sign in with `admin` and the value in `.lab/password`. Read that file only in a private session. Never include it in a screenshot, terminal recording or public issue. Use Ctrl+C to stop forwarding.

## Two dashboards

| Dashboard | Panels | Questions to answer |
|---|---:|---|
| [Access overview](http://127.0.0.1:13000/d/kg-access) · [JSON](access.json) | 10 | How many requests are pending, active, rejected or denied? How long did matching approvals take? How many grants and removals did we observe? |
| [Controller reliability](http://127.0.0.1:13000/d/kg-reliability) · [JSON](reliability.json) | 8 | Can Prometheus reach the operator? Is it completing work? Which grants need attention? How close is the next deadline? |

Both use the provisioned data source UID `kg-prom`. The [provider](provider.yaml) reads both files from a ConfigMap. The [data source](datasources.yaml) contacts Prometheus inside the namespace. The [stack](stack.yaml) uses ephemeral storage, so a restart can remove history. The lab does not expose a public load balancer.

## Read a panel correctly

First check **Scrape health** and **Last good pass**. If the target is down, inspect the actual bindings. While the operator is absent, `up` can report zero, while its own series can become stale or disappear. If it can still serve metrics but reconciliation fails, look at the timestamp of its last complete pass.

- Active counts matching requests, not distinct users. More than one binding can apply to alex.
- Managed bindings are measured before cleanup. An expiring grant can appear on the next pass as absent. Prometheus scrapes every five seconds and can miss short intermediate states.
- Reviewer denials count current phases. Once a request expires its phase changes. For an exact history use the decisions and protected API audit log.
- Mean review time uses retained positive reviews and the API creation timestamps. It is empty before the first matching approval. The panel is a mean, not a latency percentile.
- Grant and removal trends use a rolling five-minute increase. Values are estimates. The counters reset when the process restarts.
- No request names, UIDs, reasons or user names are used as metric labels. The namespace is fixed to payments.

## Alert behavior

| Alert | Condition | Operator response |
|---|---|---|
| KubeGuardUnreachable | Failed or missing scrape for 20 seconds | Inspect the Deployment and live permissions now |
| KubeGuardOverdue | Observed overdue grant for 10 seconds | Verify deadlines and remove the stale access |
| KubeGuardStalled | Last successful reconciliation older than 20 seconds for another 10 seconds | Inspect API calls, authentication and controller errors |
| KubeGuardUnexpectedGrant | Unexpected binding persists for 15 seconds | Inspect owner, UID, target role and subject |

These [rules](alerts.yaml) are evaluated by Prometheus. The lab does not send notifications. Connect a separately managed Alertmanager and an external availability check before relying on them. A Prometheus outage can hide every alert above.

## Reproduce checks

```bash
promtool check config monitoring/prometheus.yaml
promtool test rules monitoring/rules-test.yaml
bash tests/check.sh
```

The first two commands need promtool 3.17.0 on PATH. The check script also supports a Docker fallback. It checks panel positions, references, exported metric names and PromQL syntax. The live test calls Grafana's API for both dashboards and executes all their expressions through its Prometheus proxy. These checks do not judge visual appearance.

For a missing board, confirm both Grafana ConfigMap mounts and the provider path. For an empty chart, examine the target in Prometheus before changing the query. Try a longer time window. If your workstation uses an HTTP proxy, bypass it for 127.0.0.1.
