# 33. Use ECR Public for production base images in GitHub Actions

CI failed while resolving the Go and Alpine base images because `auth.docker.io`
returned HTTP 429 for failed login attempts. Both GitHub workflows now set
`BASE_IMAGE_PREFIX=public.ecr.aws/docker/library` to pull the Docker Official
Images anonymously from Amazon ECR Public. The production Dockerfile still uses
Go `1.26.2-alpine3.23` and Alpine `3.22`. Local builds default to
`docker.io/library`, and CD publishes the application image to GHCR.

To reproduce the CI image build locally, run

```sh
docker build --build-arg BASE_IMAGE_PREFIX=public.ecr.aws/docker/library \
  -f docker/Dockerfile.production -t yamata-no-orochi:ci .
```
