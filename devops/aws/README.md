# AWS deployment

Two CloudFormation stacks per environment (`dev`, `qa`, `prod`). Both pass
`cfn-lint`.

| Stack | Template | What it creates |
|-------|----------|-----------------|
| core | `aws.cfn.core.yml` | ECS execution and task roles, ECR repository, log group, artifact bucket, GitHub OIDC roles for deploys and restore drills |
| app | `aws.cfn.app.yml` | VPC (2 zones, private subnets, NAT), RDS PostgreSQL (encrypted, Multi-AZ in prod, PITR, deletion protection, forced TLS), secrets, HTTPS load balancer (TLS 1.2+, HTTP→HTTPS), WAF (per-IP rate limit, AWS common, bad-inputs, SQL injection and IP-reputation rules), ECS Fargate service (read-only root filesystem, non-root user, circuit-breaker rollback, CPU and request autoscaling) and CloudWatch alarms to an email topic |

## First deployment

1. Core stack, with `GitHubRepository=<owner>/<repo>` (and
   `CreateGitHubOidcProvider=false` if the account already has the GitHub
   provider). Do not set `CreateDeployerUser`: OIDC replaces stored keys.
2. In GitHub, create the environment `<env>` with variable
   `AWS_DEPLOY_ROLE_ARN` (core output), and `prod-drill` with
   `AWS_DRILL_ROLE_ARN` and `AWS_REGION`. Add required reviewers to `prod`.
3. Push the first image to the ECR repository (core output `AppEcrRepoUri`).
4. Request an ACM certificate for the API domain and verify it.
5. App stack with `ImageTag`, `CertificateArn`, `AlarmEmail`, `PublicUrl`,
   `AllowedOrigins`, `MailFrom`. Confirm the SNS email subscription.
6. Put the SES SMTP credentials in the secret `<service>-<env>-smtp`
   (`{"username": "...", "password": "..."}`) and force a new deployment.
7. Run Liquibase against the database from inside the VPC (credentials:
   app output `DatabaseSecretArn`).
8. Point DNS at the `LoadBalancerDns` output.

The deploy role can push images and update the ECS service. Changes to
infrastructure (the app stack itself) are made by an administrator.

## What is not here yet

- Cross-region snapshot copy (see `docs/architecture/dr-playbook.md`).
- A metrics scraper: `/metrics` is blocked at the load balancer; scrape it
  from inside the VPC (CloudWatch agent or Prometheus) with the
  `<service>-<env>-metrics-token` secret.
