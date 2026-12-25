#!/usr/bin/env bash
# Deploys the demo to Cloud Run. Run it from Google Cloud Shell, which already has
# gcloud and Docker builds. It is safe to run again.
#
# fakepay runs beside the gateway in the same service, so it is never public. It
# keeps charges in memory and forgets them when the service scales to zero.
set -euo pipefail

PROJECT="${1:?usage: deploy.sh PROJECT_ID [REGION]}"
REGION="${2:-us-central1}"
cd "$(dirname "$0")/../.."
g() { gcloud --project "$PROJECT" --quiet "$@"; }

g services enable run.googleapis.com firestore.googleapis.com artifactregistry.googleapis.com \
  cloudbuild.googleapis.com secretmanager.googleapis.com cloudscheduler.googleapis.com

g firestore databases describe --database='(default)' >/dev/null 2>&1 ||
  g firestore databases create --database='(default)' --location="$REGION" --type=firestore-native

REPO="$REGION-docker.pkg.dev/$PROJECT/sendonce"
g artifacts repositories describe sendonce --location="$REGION" >/dev/null 2>&1 ||
  g artifacts repositories create sendonce --location="$REGION" --repository-format=docker
TAG="$(git rev-parse --short HEAD)"
for part in fakepay gateway console; do
  g builds submit "$part" --tag "$REPO/$part:$TAG"
done

# Each service gets its own account with only the access it needs.
for sa in sendonce-gateway sendonce-console; do
  g iam service-accounts describe "$sa@$PROJECT.iam.gserviceaccount.com" >/dev/null 2>&1 ||
    g iam service-accounts create "$sa"
done
GATEWAY_SA="sendonce-gateway@$PROJECT.iam.gserviceaccount.com"
g projects add-iam-policy-binding "$PROJECT" --condition=None \
  --member="serviceAccount:$GATEWAY_SA" --role=roles/datastore.user >/dev/null

# Tokens are created once and kept in Secret Manager. They are never printed.
secret() {
  g secrets describe "$1" >/dev/null 2>&1 && return
  printf '%s' "$2" | g secrets create "$1" --data-file=- --replication-policy=automatic
}
SCHEDULER_TOKEN="$(openssl rand -hex 24)"
secret sendonce-scheduler-token "$SCHEDULER_TOKEN"
SCHEDULER_TOKEN="$(g secrets versions access latest --secret=sendonce-scheduler-token)"
secret sendonce-callers "n8n=$(openssl rand -hex 24),scheduler=$SCHEDULER_TOKEN"
secret sendonce-reviewers "owner=$(openssl rand -hex 24)"
for s in sendonce-callers sendonce-reviewers; do
  g secrets add-iam-policy-binding "$s" --member="serviceAccount:$GATEWAY_SA" \
    --role=roles/secretmanager.secretAccessor >/dev/null
done

# One instance at most: it caps the cost, and fakepay keeps its data in memory.
LIMITS=(--region="$REGION" --min-instances=0 --max-instances=1 --allow-unauthenticated)
g run deploy sendonce-gateway "${LIMITS[@]}" --service-account="$GATEWAY_SA" --timeout=60 \
  --container=gateway --image="$REPO/gateway:$TAG" --port=8090 --cpu=1 --memory=256Mi \
  --set-env-vars="STORE=firestore,FIRESTORE_PROJECT=$PROJECT,FAKEPAY_URL=http://localhost:8080" \
  --set-secrets="GATEWAY_CALLERS=sendonce-callers:latest,GATEWAY_REVIEWERS=sendonce-reviewers:latest" \
  --container=fakepay --image="$REPO/fakepay:$TAG" --cpu=1 --memory=128Mi
GATEWAY_URL="$(g run services describe sendonce-gateway --region="$REGION" --format='value(status.url)')"

g run deploy sendonce-console "${LIMITS[@]}" --image="$REPO/console:$TAG" --port=3000 --memory=512Mi \
  --service-account="sendonce-console@$PROJECT.iam.gserviceaccount.com" --set-env-vars="GATEWAY_URL=$GATEWAY_URL"

# There is no CPU between requests, so recovery has to be called from outside.
JOB=(--location="$REGION" --schedule='*/5 * * * *' --uri="$GATEWAY_URL/v1/recover" --http-method=POST)
if g scheduler jobs describe sendonce-recover --location="$REGION" >/dev/null 2>&1; then
  g scheduler jobs update http sendonce-recover "${JOB[@]}" --update-headers="Authorization=Bearer $SCHEDULER_TOKEN" >/dev/null
else
  g scheduler jobs create http sendonce-recover "${JOB[@]}" --headers="Authorization=Bearer $SCHEDULER_TOKEN" >/dev/null
fi

echo "Gateway: $GATEWAY_URL"
echo "Console: $(g run services describe sendonce-console --region="$REGION" --format='value(status.url)')"
echo "Read your reviewer token with:"
echo "  gcloud --project $PROJECT secrets versions access latest --secret=sendonce-reviewers"
