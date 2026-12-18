#!/usr/bin/env bash
# Monthly restore drill: restore the live database to its latest restorable
# time as a NEW, private instance, wait until it is available, report how
# long that took (our real recovery time), then delete it.
#
#   SERVICE=vidhya-service ENVIRONMENT=prod scripts/rds-restore-drill.sh
#
# VERIFY_CMD (optional) runs while the copy is up, with RESTORED_HOST set,
# e.g. an ECS one-off task in the VPC that runs scripts/backup-verify.sh
# against it. The live instance is only read from, never changed; the IAM
# role in aws.cfn.core.yml (restore-drill) cannot delete anything except
# instances named *-restore-drill-*.
set -euo pipefail

SERVICE="${SERVICE:-vidhya-service}"
: "${ENVIRONMENT:?set ENVIRONMENT (dev, qa, prod)}"
source_id="$SERVICE-$ENVIRONMENT"
drill_id="$source_id-restore-drill-$(date +%Y%m%d%H%M)"

cleanup() {
  if aws rds describe-db-instances --db-instance-identifier "$drill_id" >/dev/null 2>&1; then
    echo "deleting $drill_id..."
    aws rds delete-db-instance --db-instance-identifier "$drill_id" \
      --skip-final-snapshot --delete-automated-backups >/dev/null
  fi
}
trap cleanup EXIT

read -r subnet_group sg param_group latest < <(aws rds describe-db-instances \
  --db-instance-identifier "$source_id" \
  --query 'DBInstances[0].[DBSubnetGroup.DBSubnetGroupName, VpcSecurityGroups[0].VpcSecurityGroupId, DBParameterGroups[0].DBParameterGroupName, LatestRestorableTime]' \
  --output text)
echo "source $source_id, latest restorable time $latest"

started=$(date +%s)
aws rds restore-db-instance-to-point-in-time \
  --source-db-instance-identifier "$source_id" \
  --target-db-instance-identifier "$drill_id" \
  --use-latest-restorable-time \
  --db-subnet-group-name "$subnet_group" \
  --vpc-security-group-ids "$sg" \
  --db-parameter-group-name "$param_group" \
  --no-publicly-accessible --no-multi-az --no-deletion-protection \
  --tags Key=purpose,Value=restore-drill >/dev/null
echo "restoring into $drill_id..."
aws rds wait db-instance-available --db-instance-identifier "$drill_id"
elapsed=$(( $(date +%s) - started ))

RESTORED_HOST=$(aws rds describe-db-instances --db-instance-identifier "$drill_id" \
  --query 'DBInstances[0].Endpoint.Address' --output text)
export RESTORED_HOST
echo "restored in $((elapsed / 60)) min $((elapsed % 60)) s at $RESTORED_HOST"

if [ -n "${VERIFY_CMD:-}" ]; then
  echo "verifying: $VERIFY_CMD"
  bash -c "$VERIFY_CMD"
fi

# Recovery-time objective from docs/architecture/dr-playbook.md.
RTO_SECONDS="${RTO_SECONDS:-3600}"
if [ "$elapsed" -gt "$RTO_SECONDS" ]; then
  echo "FAIL: restore took longer than the ${RTO_SECONDS}s recovery-time objective"
  exit 1
fi
echo "OK: point-in-time restore within the recovery-time objective"
