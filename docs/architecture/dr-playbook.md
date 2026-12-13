# Disaster Recovery Playbook (Pilot)

1. **Aurora failure**: Fail over to Aurora reader/writer per AWS console; update `DB_HOST` in ECS task if endpoint changes.
2. **Corrupt deploy**: Roll ECS service to previous task definition image tag via CloudFormation `ContainerImageTag`.
3. **Data loss**: Restore Aurora from latest automated snapshot; re-run Liquibase only if schema drifted.
4. **Secrets compromise**: Rotate `JWT_SECRET` and DB password in Secrets Manager; invalidate all refresh tokens (`DELETE FROM refresh_tokens`).

RPO: Aurora automated backup window (typically 24h). RTO target: 4 hours for pilot environments.
