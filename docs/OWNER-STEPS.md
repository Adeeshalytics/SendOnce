# Steps only the owner can do

These need your own accounts. Nothing else in the project depends on them.

## 1. The n8n node

Published. GitHub publishes new versions through npm's trusted publisher, so there is
no token to store.

1. Save your npm recovery codes somewhere safe. They get you back in if you lose your
   second factor.
2. To release a version, raise it in `n8n-node/package.json` and
   `n8n-node/package-lock.json`, merge that, and push a tag such as
   `n8n-node-v0.1.2`. A published version can never be changed or reused.
3. Optional: submit it at https://creators.n8n.io/nodes for verification. Use 0.1.1 or
   later, because 0.1.0 has no provenance. Once verified, users do not need
   `N8N_UNVERIFIED_PACKAGES_ENABLED`.

## 2. Deploy the Cloud Run demo

1. Create a Google Cloud project and link a billing account. Cloud Run needs one
   even when the usage is free.
2. Add a budget alert. An alert warns you; it does not stop spending.
3. In Cloud Shell, clone the repository and run
   `bash deploy/cloudrun/deploy.sh YOUR_PROJECT_ID`.

The script limits each service to one instance that scales to zero. That should
stay within the free limits for a small demo, but it is not a guarantee of $0.
To remove everything, delete the project.

## 3. Run the agent comparison

Create a Gemini API key at https://aistudio.google.com/apikey, on a project without
billing so that it stays on the free tier. Then follow `agent/README.md`. Free-tier
prompts may be used to improve Google's products, so use only the made-up cases.

## 4. Find outside users

Ask a few n8n users to install the node and tell you where they got stuck. Record
what they said, not what you hoped to hear.
