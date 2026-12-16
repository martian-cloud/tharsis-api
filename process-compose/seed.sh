#!/usr/bin/env bash
# Seeds a dev environment with sample data: a group tree and workspaces like the review apps', variables, the
# hello/random module, and a few runs. The runs use the local job dispatcher, which runs jobs inside the API
# process. Run through `process-compose/env.sh seed`, which exports the DEV_* variables this script reads.
#
# Seeding is skipped when the database already has the `cts` group, so it is safe to run again.
set -euo pipefail

: "${DEV_API_URL:?run this through process-compose/env.sh seed}"

ADMIN_EMAIL="$THARSIS_ADMIN_USER_EMAIL"
ADMIN_PASSWORD="$THARSIS_ADMIN_USER_PASSWORD"
# A CLI home of its own, so the seed doesn't touch ~/.tharsis.
CLI_HOME="$DEV_STATE_DIR/cli-home"
WORK_DIR="$DEV_STATE_DIR/seed"
MODULE_FILE="$(dirname "${BASH_SOURCE[0]}")/seed/module-hello-random.tf"

info() { printf '%s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

db_scalar() {
    docker exec -i "$DEV_DB_CONTAINER" psql -U postgres -d tharsis -v ON_ERROR_STOP=1 -tAc "$1"
}

# t runs the Tharsis CLI as the admin user, printing its output only when it fails.
t() {
    local out rc
    set +e
    out=$(HOME="$CLI_HOME" tharsis -p dev "$@" 2>&1)
    rc=$?
    set -e
    if [ $rc -ne 0 ]; then
        printf '%s\n' "$out" >&2
    fi
    return $rc
}

login() {
    local jar
    jar=$(mktemp)
    curl -fsS -c "$jar" -o /dev/null -H 'Content-Type: application/json' \
        -d "$(jq -n --arg u "$ADMIN_EMAIL" --arg p "$ADMIN_PASSWORD" '{username: $u, password: $p}')" \
        "$DEV_API_URL/v1/sessions" || { rm -f "$jar"; die "could not sign in as $ADMIN_EMAIL"; }
    THARSIS_STATIC_TOKEN=$(awk '$6 == "tharsis_access_token" { print $7 }' "$jar")
    rm -f "$jar"
    [ -n "$THARSIS_STATIC_TOKEN" ] || die "the sign-in response had no access token"
    export THARSIS_STATIC_TOKEN
}

configure_cli() {
    mkdir -p "$CLI_HOME"
    HOME="$CLI_HOME" tharsis configure -profile dev -http-endpoint "$DEV_API_URL" >/dev/null
}

create_groups_and_workspaces() {
    info "Creating groups and workspaces..."
    t group create -if-not-exists -description "CTS team group" cts
    t group create -if-not-exists -parent-group-id "trn:group:cts" -description "Platform infrastructure" platform
    t group create -if-not-exists -parent-group-id "trn:group:cts" -description "Application deployments" applications
    t group create -if-not-exists -parent-group-id "trn:group:cts" -description "Shared modules" shared
    t group create -if-not-exists -parent-group-id "trn:group:cts" -description "Data services" data

    t group create -if-not-exists -parent-group-id "trn:group:cts/platform" -description "Network infrastructure" networking
    t group create -if-not-exists -parent-group-id "trn:group:cts/platform" -description "Compute resources" compute
    t group create -if-not-exists -parent-group-id "trn:group:cts/platform" -description "Security and IAM" security
    t group create -if-not-exists -parent-group-id "trn:group:cts/applications" -description "Frontend services" frontend
    t group create -if-not-exists -parent-group-id "trn:group:cts/applications" -description "Backend services" backend
    t group create -if-not-exists -parent-group-id "trn:group:cts/data" -description "Databases" databases
    t group create -if-not-exists -parent-group-id "trn:group:cts/data" -description "Caching layer" caching

    t workspace create -if-not-exists -parent-group-id "trn:group:cts/platform/networking" -description "VPC configuration" vpc
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/platform/networking" -description "DNS and Route53" dns
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/platform/compute" -description "EKS cluster" eks-cluster
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/platform/compute" -description "Auto scaling groups" asg
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/platform/security" -description "IAM roles and policies" iam
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/applications/frontend" -description "Web application" web-app
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/applications/backend" -description "API service" api-service
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/data/databases" -description "PostgreSQL RDS" postgres
    t workspace create -if-not-exists -parent-group-id "trn:group:cts/data/caching" -description "Redis cluster" redis
}

create_variables() {
    info "Creating variables..."
    t workspace set-terraform-var -key name -value vpc-dev "trn:workspace:cts/platform/networking/vpc"
    t workspace set-terraform-var -key environment -value dev "trn:workspace:cts/platform/networking/vpc"
    t workspace set-terraform-var -key name -value eks-dev "trn:workspace:cts/platform/compute/eks-cluster"
    t workspace set-terraform-var -key instance_count -value 3 "trn:workspace:cts/platform/compute/eks-cluster"

    mkdir -p "$WORK_DIR"
    printf 'TF_LOG=INFO\n' > "$WORK_DIR/platform.env"
    printf 'AWS_DEFAULT_REGION=us-east-2\n' > "$WORK_DIR/cts.env"
    t group set-environment-vars -env-var-file "$WORK_DIR/platform.env" "trn:group:cts/platform"
    t group set-environment-vars -env-var-file "$WORK_DIR/cts.env" "trn:group:cts"
}

create_module() {
    info "Uploading the hello/random module..."
    mkdir -p "$WORK_DIR/module-hello-random"
    cp "$MODULE_FILE" "$WORK_DIR/module-hello-random/main.tf"
    t module create -private=false -group-id "trn:group:cts/shared" hello/random
    t module upload-version -version 1.0.0 -directory-path "$WORK_DIR/module-hello-random" \
        "trn:terraform_module:cts/shared/hello/random"
}

# write_config writes a Terraform configuration that needs no provider download or credentials.
write_config() {
    local dir=$1 input=$2
    mkdir -p "$dir"
    cat > "$dir/main.tf" <<EOF
resource "terraform_data" "seed" {
  input = "$input"
}

output "id" {
  value = terraform_data.seed.id
}
EOF
}

# annotations prints -annotation flags describing the worktree's git state, so runs show the annotation UI.
annotations() {
    local branch commit
    branch=$(git -C "$DEV_ROOT_DIR" rev-parse --abbrev-ref HEAD 2>/dev/null || true)
    commit=$(git -C "$DEV_ROOT_DIR" rev-parse --short=8 HEAD 2>/dev/null || true)
    [ -z "$branch" ] || printf -- '-annotation\n%s\n' "$(jq -nc --arg v "$branch" '{key: "branch", value: $v}')"
    [ -z "$commit" ] || printf -- '-annotation\n%s\n' "$(jq -nc --arg v "$commit" '{key: "commit", value: $v}')"
}

trigger_runs() {
    info "Starting runs (each takes about 15 seconds)..."
    local ok="$WORK_DIR/config-ok" changed="$WORK_DIR/config-changed"
    local annotation_args=() line pids=() pid failed=0
    write_config "$ok" "dev-seed"
    write_config "$changed" "dev-seed-v2"
    while IFS= read -r line; do annotation_args+=("$line"); done < <(annotations)

    # Applies that succeed. vpc gets a second apply after the first, to show a run history with a change.
    ( t apply -auto-approve -directory-path "$ok" ${annotation_args[@]+"${annotation_args[@]}"} "trn:workspace:cts/platform/networking/vpc" \
        && t apply -auto-approve -directory-path "$changed" "trn:workspace:cts/platform/networking/vpc" ) &
    pids+=($!)
    t apply -auto-approve -directory-path "$ok" ${annotation_args[@]+"${annotation_args[@]}"} "trn:workspace:cts/platform/compute/eks-cluster" &
    pids+=($!)
    t apply -auto-approve -directory-path "$ok" "trn:workspace:cts/applications/frontend/web-app" &
    pids+=($!)
    t apply -auto-approve -directory-path "$ok" "trn:workspace:cts/data/databases/postgres" &
    pids+=($!)
    # A speculative plan, which never applies.
    t plan -directory-path "$ok" "trn:workspace:cts/platform/networking/dns" &
    pids+=($!)
    for pid in "${pids[@]}"; do
        wait "$pid" || failed=$((failed + 1))
    done
    [ "$failed" -eq 0 ] || info "  $failed of the runs that should succeed failed; see process-compose/env.sh logs api"
}

main() {
    command -v tharsis >/dev/null 2>&1 || { info "Skipping the seed: the Tharsis CLI (tharsis) is not installed."; return 0; }
    command -v jq >/dev/null 2>&1 || { info "Skipping the seed: jq is not installed."; return 0; }

    if [ "$(db_scalar "select count(*) from groups where name = 'cts' and parent_id is null")" != "0" ]; then
        info "Already seeded."
        return 0
    fi

    login
    configure_cli
    # Creating a top-level group needs admin mode.
    t admin activate
    create_groups_and_workspaces
    create_variables
    create_module
    t admin deactivate
    trigger_runs
    info "Seed complete."
}

main "$@"
