# Data Residency (Pilot)

- **Primary store**: PostgreSQL (local Docker or Aurora in deployment region).
- **Notifications**: `notification_outbox` rows only; no third-party delivery in pilot (queued locally).
- **Backups**: Aurora snapshots remain in the same AWS region as the cluster.
- **Cross-border**: No cross-region replication in pilot; configure per-school policy before multi-region production.
