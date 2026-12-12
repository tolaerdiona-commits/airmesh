# AI service. Runtime dependencies come from requirements.lock, which is
# exported from uv.lock (CI checks the two agree) and installed by hash.

FROM python:3.13-slim@sha256:168d3a5d10f2152f8e8d77b6843ac82c22a846cfefeef7afdf9aa630404e82a7
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PYTHONPATH=/app/src
WORKDIR /app
COPY requirements.lock ./
RUN pip install --require-hashes --no-deps --only-binary=:all: -r requirements.lock
COPY src ./src
RUN groupadd --gid 65532 airmesh && useradd --uid 65532 --gid 65532 --no-create-home --shell /usr/sbin/nologin airmesh
USER 65532:65532
EXPOSE 8090
CMD ["python", "-m", "airmesh_ai"]
