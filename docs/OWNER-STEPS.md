# Steps only the owner can do

These need your own accounts. Nothing else in the project depends on them.

## 1. Publish the n8n node

Version 0.1.0 is published. It was published by hand, which needs two-factor
authentication on the npm account. GitHub can publish later versions without a token.

1. Save your npm recovery codes somewhere safe. They are the only way back in if you
   lose your second factor.
2. On npmjs.com, open the package's settings and add a trusted publisher:
   GitHub Actions, owner `Adeeshalytics`, repository `SendOnce`, workflow
   `publish-node.yml`. Under allowed actions, also select `npm publish`. It is off by
   default, and the workflow fails without it.
3. For later versions, raise the version in `n8n-node/package.json`, merge it, and
   push a tag such as `n8n-node-v0.1.1`. That publishes with provenance.
4. Optional: submit it at https://creators.n8n.io/nodes for verification. This needs a
   version published from GitHub, because 0.1.0 has no provenance. Once
   verified, users do not need `N8N_UNVERIFIED_PACKAGES_ENABLED`.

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
