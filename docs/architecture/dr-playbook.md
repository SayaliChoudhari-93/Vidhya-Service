# Disaster Recovery Playbook

Infrastructure: `devops/aws/aws.cfn.app.yml` (RDS PostgreSQL 16, Multi-AZ in
prod, encrypted, point-in-time recovery for 14 days, deletion protection).

| Objective | Target | How it is proven |
|-----------|--------|------------------|
| RPO (data we can lose) | 5 minutes | RDS point-in-time recovery (transaction logs shipped every 5 minutes) |
| RTO (time to be back) | 1 hour | Monthly `restore-drill` workflow fails if a restore takes longer |
| Backup is usable | every month and every CI run | `scripts/backup-verify.sh` restores a dump and compares every table |

1. **Database instance or zone failure**: Multi-AZ fails over automatically
   (1–2 minutes); the endpoint name does not change. `/readyz` returns 503
   meanwhile, so the load balancer holds traffic instead of serving errors.
2. **Bad deploy**: the ECS deployment circuit breaker rolls back a release
   whose tasks fail readiness. To roll back by hand, redeploy the app stack
   with the previous `ImageTag`. If the release changed the schema, roll
   that back too (`docs/operations/database-changes.md`).
3. **Data loss or corruption** (bad script, wrong bulk update):
   - restore to a point in time just before the incident as a new instance
     (`aws rds restore-db-instance-to-point-in-time`, or the commands in
     `scripts/rds-restore-drill.sh` without the delete);
   - run `scripts/backup-verify.sh` against it to check it is complete;
   - either copy the affected rows back, or point the app stack at the new
     instance and retire the old one.
4. **Secrets compromise**: rotate the secret in Secrets Manager and force a
   new deployment. Rotating `JWT_SECRET` signs everyone out; also run
   `DELETE FROM refresh_tokens`. Never rotate the MFA key without first
   exporting enrolments: every authenticator would stop working.
5. **Region loss**: not covered by this stack. Copy automated snapshots to
   a second region (RDS cross-region backup replication) before the first
   school goes live if the contract requires it.
