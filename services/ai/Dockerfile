# The build context is the root of the repository, because the service needs contracts/.
# The service and the evals turn plans into blocks with the same code as the API.
FROM golang:1.27.5-alpine AS blocks
WORKDIR /src
COPY services/api/go.mod services/api/go.sum ./
RUN go mod download
COPY services/api ./
RUN CGO_ENABLED=0 go build -trimpath -o /plan-blocks ./cmd/blocks

FROM python:3.14.11-slim AS base
# The same layout as in the repository.
WORKDIR /srv/services/ai
COPY services/ai/requirements.txt ./
RUN pip install --no-cache-dir --disable-pip-version-check -r requirements.txt
COPY contracts /srv/contracts
COPY services/ai/app ./app
# The service checks every plan with the same code that builds it in the API.
COPY --from=blocks /plan-blocks /usr/local/bin/
ENV PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1

FROM base AS test
COPY services/ai/tests ./tests
COPY services/ai/evals ./evals
CMD ["python", "-m", "unittest", "-v"]

FROM base AS evals
COPY services/ai/evals ./evals
ENTRYPOINT ["python", "-m", "evals"]

FROM base
USER nobody
CMD ["python", "-m", "app"]
