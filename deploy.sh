#!/usr/bin/env bash
# Discover Dockerfiles under docker/<os>/<version>/ and build + push to Docker Hub.
#
# Multi-arch by default: one tag for both amd64 and arm64 via buildx.
#   izetmolla/containerws:ubuntu-24.10  →  linux/amd64 + linux/arm64
#
# Image naming:
#   izetmolla/containerws:<os>-<version>         ← Dockerfile
#   izetmolla/containerws:<os>-<version>-<extra> ← Dockerfile.<extra>
#   izetmolla/containerws:latest                 ← also applied to ubuntu-26.04
#
# Toolkit images (tools/binoptimization) are NOT built here — publish them
# manually. OS Dockerfiles import BINOPT_IMAGE (default: izetmolla/binoptimization:latest).
#
# If docker/<os>/<version>/publish.sh exists, that script is used instead.
#
# Usage:
#   ./deploy.sh
#   ./deploy.sh ubuntu 24.10
#   ./deploy.sh --latest           # only ubuntu-26.04 + :latest
#   ./deploy.sh --platform linux/arm64
#   ./deploy.sh --no-push          # host arch only, load locally
#   ./deploy.sh --multithread      # parallel builds (one worker per CPU)
#   ./deploy.sh --dry-run
#   ./deploy.sh --list
#   ./deploy.sh --github-release           # bump patch, tag, GoReleaser, GitHub Release
#   ./deploy.sh --github-release minor
#   ./deploy.sh --github-release v0.2.0

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DOCKER_DIR="${ROOT}/docker"
DOCKER_USER="${DOCKER_USER:-izetmolla}"
IMAGE_REPO="${IMAGE_REPO:-${DOCKER_USER}/containerws}"
BINOPT_IMAGE="${BINOPT_IMAGE:-${DOCKER_USER}/binoptimization:latest}"

# Canonical :latest points at this OS/version (base Dockerfile only).
LATEST_OS="${LATEST_OS:-ubuntu}"
LATEST_VERSION="${LATEST_VERSION:-26.04}"

DEFAULT_PLATFORMS="linux/amd64,linux/arm64"
PLATFORMS="${PLATFORMS:-${DEFAULT_PLATFORMS}}"
BUILDER="${BUILDER:-containerws-deploy}"

DRY_RUN=false
DO_PUSH=true
LIST_ONLY=false
LATEST_ONLY=false
MULTITHREAD=false
GITHUB_RELEASE=false
RELEASE_BUMP="patch"
RELEASE_BUMP_SET=false
RELEASE_YES=false
SKIP_BREW=false
SNAPSHOT=false
DOCKER_ONLY_FLAG=false
# JOBS from env enables parallel mode when set to a positive integer.
JOBS="${JOBS:-0}"
FILTER_OS=""
FILTER_VERSION=""
EXTRA_ARGS=()

usage() {
  cat <<EOF
Usage: $(basename "$0") [options] [os] [version]

Scan ${DOCKER_DIR}/<os>/<version>/ for Dockerfiles, build a multi-arch image
(linux/amd64 + linux/arm64 by default) under one tag, and push to Docker Hub.

  ${IMAGE_REPO}:ubuntu-24.10  ←  docker/ubuntu/24.10/Dockerfile

Does not build tools/* (e.g. binoptimization) — publish those manually.
OS builds import: ${BINOPT_IMAGE}

Options:
  --dry-run              Print commands only
  --no-push              Docker: build host arch and load locally. With --github-release: publish the release, leave the git tag unpushed
  --list                 List discovered images and exit
  --latest               Build and push only ${LATEST_OS}-${LATEST_VERSION} and :latest
  --platform <list>      Override platforms (default: ${DEFAULT_PLATFORMS})
  --multithread          Build version dirs in parallel (uses all CPUs)
  --multithreat          Alias for --multithread
  --jobs <N>             Max parallel builds (implies --multithread; default: nproc)
  --github-release [bump]
                         Default: bump patch, create the tag, build binaries
                         with GoReleaser, publish the GitHub Release, and push
                         the branch and tag. bump: patch | minor | major | vX.Y.Z
  --yes                  Skip the release confirmation prompt
  --skip-brew            With --github-release, publish the GitHub Release only
  --snapshot             With --github-release, build dist/ and skip publishing
  -h, --help             Show this help

Arguments:
  os                     Limit to one OS folder (e.g. ubuntu)
  version                Limit to one version folder (e.g. 24.10)

Env:
  DOCKER_USER   Registry namespace (default: izetmolla)
  IMAGE_REPO    OS image repo (default: izetmolla/containerws)
  BINOPT_IMAGE  Toolkit tag imported by OS Dockerfiles
                (default: izetmolla/binoptimization:latest)
  PLATFORMS     Same as --platform
  BUILDER       buildx builder name (default: containerws-deploy)
  JOBS          Same as --jobs
  LATEST_OS     OS folder that also gets :latest (default: ubuntu)
  LATEST_VERSION  Version that also gets :latest (default: 26.04)

Examples:
  $(basename "$0")                              # all OS → push amd64+arm64
  $(basename "$0") ubuntu 24.10                 # one OS tag, both arches
  $(basename "$0") --latest                     # ubuntu-26.04 + :latest only
  $(basename "$0") --platform linux/arm64       # arm64 only
  $(basename "$0") --no-push                    # local host-arch build
  $(basename "$0") --multithread                # parallel builds across all CPUs
  $(basename "$0") --jobs 4                     # at most 4 concurrent builds
  $(basename "$0") --dry-run
  $(basename "$0") --github-release              # patch bump, publish, and push
  $(basename "$0") --github-release minor
  $(basename "$0") --github-release v0.2.0
  $(basename "$0") --github-release --dry-run    # print the next tag only
EOF
}

log() { printf '[deploy] %s\n' "$*"; }
die() { printf '[deploy] error: %s\n' "$*" >&2; exit 1; }

host_platform() {
  local arch
  arch="$(uname -m)"
  case "${arch}" in
    x86_64) printf 'linux/amd64\n' ;;
    aarch64|arm64) printf 'linux/arm64\n' ;;
    armv7l) printf 'linux/arm/v7\n' ;;
    *) die "unsupported host arch: ${arch}" ;;
  esac
}

cpu_count() {
  local n
  n="$(nproc 2>/dev/null || getconf _NPROCESSORS_ONLN 2>/dev/null || echo 1)"
  [[ "${n}" =~ ^[1-9][0-9]*$ ]] || n=1
  printf '%s\n' "${n}"
}

is_multi_platform() {
  [[ "${PLATFORMS}" == *","* ]]
}

if [[ "${JOBS}" =~ ^[1-9][0-9]*$ ]]; then
  MULTITHREAD=true
elif [[ "${JOBS}" == "0" ]]; then
  :
else
  die "JOBS must be a positive integer (got: ${JOBS})"
fi

while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run) DRY_RUN=true; EXTRA_ARGS+=(--dry-run); shift ;;
    --no-push)
      DO_PUSH=false
      EXTRA_ARGS+=(--no-push)
      # Local --load cannot be multi-arch; default to host unless user set PLATFORMS
      if [[ "${PLATFORMS}" == "${DEFAULT_PLATFORMS}" ]]; then
        PLATFORMS="$(host_platform)"
      fi
      shift
      ;;
    --list) LIST_ONLY=true; DOCKER_ONLY_FLAG=true; shift ;;
    --latest) LATEST_ONLY=true; DOCKER_ONLY_FLAG=true; shift ;;
    --platform)
      [[ $# -ge 2 ]] || die "--platform requires a value"
      PLATFORMS="$2"
      EXTRA_ARGS+=(--platform "$2")
      DOCKER_ONLY_FLAG=true
      shift 2
      ;;
    --multithread|--multithreat)
      MULTITHREAD=true
      DOCKER_ONLY_FLAG=true
      shift
      ;;
    --jobs)
      [[ $# -ge 2 ]] || die "--jobs requires a value"
      [[ "$2" =~ ^[1-9][0-9]*$ ]] || die "--jobs must be a positive integer"
      JOBS="$2"
      MULTITHREAD=true
      DOCKER_ONLY_FLAG=true
      shift 2
      ;;
    --github-release)
      GITHUB_RELEASE=true
      shift
      if [[ $# -gt 0 && "$1" =~ ^(major|minor|patch|v[0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
        RELEASE_BUMP="$1"
        RELEASE_BUMP_SET=true
        shift
      fi
      ;;
    --yes|-y) RELEASE_YES=true; shift ;;
    --skip-brew) SKIP_BREW=true; shift ;;
    --snapshot) SNAPSHOT=true; shift ;;
    -h|--help) usage; exit 0 ;;
    -*)
      die "unknown option: $1"
      ;;
    *)
      if [[ "${GITHUB_RELEASE}" == true && "$1" =~ ^(major|minor|patch|v[0-9]+\.[0-9]+\.[0-9]+)$ ]]; then
        RELEASE_BUMP="$1"
        RELEASE_BUMP_SET=true
        shift
        continue
      fi
      if [[ -z "${FILTER_OS}" ]]; then
        FILTER_OS="$1"
        DOCKER_ONLY_FLAG=true
      elif [[ -z "${FILTER_VERSION}" ]]; then
        FILTER_VERSION="$1"
        DOCKER_ONLY_FLAG=true
      else
        die "unexpected argument: $1"
      fi
      shift
      ;;
  esac
done

if [[ "${MULTITHREAD}" == true && "${JOBS}" -le 0 ]]; then
  JOBS="$(cpu_count)"
fi

# --latest: only the canonical image that also receives :latest.
if [[ "${GITHUB_RELEASE}" != true && "${LATEST_ONLY}" == true ]]; then
  if [[ -n "${FILTER_OS}" && "${FILTER_OS}" != "${LATEST_OS}" ]]; then
    die "--latest only builds ${LATEST_OS}-${LATEST_VERSION} (got os ${FILTER_OS})"
  fi
  if [[ -n "${FILTER_VERSION}" && "${FILTER_VERSION}" != "${LATEST_VERSION}" ]]; then
    die "--latest only builds ${LATEST_OS}-${LATEST_VERSION} (got version ${FILTER_VERSION})"
  fi
  FILTER_OS="${LATEST_OS}"
  FILTER_VERSION="${LATEST_VERSION}"
fi

# Multi-arch images must be pushed (cannot docker load a manifest list)
if [[ "${GITHUB_RELEASE}" != true ]] && is_multi_platform && [[ "${DO_PUSH}" != true ]]; then
  die "multi-platform builds require push (omit --no-push, or use --platform $(host_platform))"
fi

run() {
  if [[ "${DRY_RUN}" == true ]]; then
    printf '+'
    printf ' %q' "$@"
    printf '\n'
    return 0
  fi
  "$@"
}

require_buildx() {
  if ! command -v docker >/dev/null 2>&1; then
    die "docker not found in PATH"
  fi

  local buildx_out=""
  if ! buildx_out="$(docker buildx version 2>&1)"; then
    die "docker buildx is missing or broken (needed for multi-arch).

  Install the Buildx plugin, then re-run:
    # Debian/Ubuntu (Docker CE)
    apt-get update && apt-get install -y docker-buildx-plugin
    # or: https://docs.docker.com/build/install-buildx/

  Verify:
    docker version
    docker buildx version

  Last error:
    ${buildx_out}"
  fi
  log "buildx: ${buildx_out}"
}

ensure_builder() {
  require_buildx

  if docker buildx inspect "${BUILDER}" >/dev/null 2>&1; then
    run docker buildx use "${BUILDER}"
    run docker buildx inspect --bootstrap >/dev/null
    return 0
  fi

  if [[ "${BUILDER}" == "default" ]]; then
    run docker buildx use default
    run docker buildx inspect --bootstrap >/dev/null
    return 0
  fi

  log "creating buildx builder: ${BUILDER}"
  # network=host: buildkit can resolve Docker Hub (bridge DNS to 8.8.4.4 often times out)
  if [[ "${DRY_RUN}" == true ]]; then
    run docker buildx create --name="${BUILDER}" --driver=docker-container --driver-opt=network=host --bootstrap --use
    return 0
  fi

  local create_err=""
  if ! create_err="$(
    docker buildx create \
      --name="${BUILDER}" \
      --driver=docker-container \
      --driver-opt=network=host \
      --bootstrap \
      --use 2>&1
  )"; then
    if [[ "${create_err}" == *"unknown flag: --name"* ]] || [[ "${create_err}" == *"unknown flag: --driver"* ]]; then
      die "docker buildx create failed — Buildx plugin is not usable on this host.

  Symptom: ${create_err}

  Fix:
    apt-get install -y docker-buildx-plugin
    # or: curl -fsSL https://get.docker.com | sh
  Then: docker buildx version"
    fi
    die "docker buildx create failed: ${create_err}"
  fi
  run docker buildx inspect --bootstrap >/dev/null
}

# docker/<os>/<version>/Dockerfile → izetmolla/containerws:<os>-<version>
image_tag_for() {
  local dockerfile="$1"
  local dir os version base extra

  dir="$(dirname "${dockerfile}")"
  version="$(basename "${dir}")"
  os="$(basename "$(dirname "${dir}")")"
  base="$(basename "${dockerfile}")"

  # Ignore files are not Dockerfiles (e.g. Dockerfile.dockerignore).
  [[ "${base}" == *.dockerignore ]] && return 1

  if [[ "${base}" == "Dockerfile" ]]; then
    printf '%s:%s-%s\n' "${IMAGE_REPO}" "${os}" "${version}"
    return 0
  fi
  if [[ "${base}" == Dockerfile.* ]]; then
    extra="${base#Dockerfile.}"
    [[ "${extra}" == "app" ]] && return 1
    printf '%s:%s-%s-%s\n' "${IMAGE_REPO}" "${os}" "${version}" "${extra}"
    return 0
  fi
  return 1
}

# True when this tag is the canonical workspace image that should also be :latest.
is_latest_source_tag() {
  local tag="$1"
  [[ "${tag}" == "${IMAGE_REPO}:${LATEST_OS}-${LATEST_VERSION}" ]]
}

latest_tag() {
  printf '%s:latest\n' "${IMAGE_REPO}"
}

build_version() {
  git -C "${ROOT}" describe --tags --always --dirty 2>/dev/null || echo dev
}

build_commit() {
  git -C "${ROOT}" rev-parse --short HEAD 2>/dev/null || echo unknown
}

deploy_dockerfile() {
  local dockerfile="$1"
  local tag out version commit
  local -a tags=() tag_args=()

  tag="$(image_tag_for "${dockerfile}")" || return 0
  tags=("${tag}")
  if is_latest_source_tag "${tag}"; then
    tags+=("$(latest_tag)")
  fi

  if [[ "${LIST_ONLY}" == true ]]; then
    local t
    for t in "${tags[@]}"; do
      printf '%s\t%s\t(%s)\n' "${t}" "${dockerfile#"${ROOT}"/}" "${PLATFORMS}"
    done
    return 0
  fi

  version="$(build_version)"
  commit="$(build_commit)"

  log "building ${tag}"
  log "  dockerfile: ${dockerfile#"${ROOT}"/}"
  log "  platforms:  ${PLATFORMS}"
  log "  version:    ${version} (${commit})"
  log "  binopt:     ${BINOPT_IMAGE} (must already exist on Hub / local)"
  if is_latest_source_tag "${tag}"; then
    log "  also tag:   $(latest_tag)"
  fi

  if [[ "${DO_PUSH}" == true ]]; then
    out=--push
  else
    out=--load
  fi

  local t
  for t in "${tags[@]}"; do
    tag_args+=(-t "${t}")
  done

  run docker buildx build \
    --platform "${PLATFORMS}" \
    -f "${dockerfile}" \
    "${tag_args[@]}" \
    --build-arg "VERSION=${version}" \
    --build-arg "COMMIT_SHA=${commit}" \
    --build-arg "BINOPT_IMAGE=${BINOPT_IMAGE}" \
    "${out}" \
    "${ROOT}"

  if [[ "${DO_PUSH}" == true ]]; then
    log "pushed ${tag} (${PLATFORMS})"
    if is_latest_source_tag "${tag}"; then
      log "pushed $(latest_tag) ← ${LATEST_OS}-${LATEST_VERSION}"
    fi
    log "verify: docker buildx imagetools inspect ${tag}"
  else
    log "loaded ${tag} locally (${PLATFORMS})"
    if is_latest_source_tag "${tag}"; then
      log "loaded $(latest_tag) locally ← ${LATEST_OS}-${LATEST_VERSION}"
    fi
  fi
}

discover_version_dirs() {
  local dir os version f has_df

  [[ -d "${DOCKER_DIR}" ]] || die "docker directory not found: ${DOCKER_DIR}"

  while IFS= read -r -d '' dir; do
    version="$(basename "${dir}")"
    os="$(basename "$(dirname "${dir}")")"

    if [[ -n "${FILTER_OS}" && "${os}" != "${FILTER_OS}" ]]; then
      continue
    fi
    if [[ -n "${FILTER_VERSION}" && "${version}" != "${FILTER_VERSION}" ]]; then
      continue
    fi

    # Require at least one real Dockerfile (ignore Dockerfile.dockerignore).
    has_df=0
    for f in "${dir}/Dockerfile" "${dir}"/Dockerfile.*; do
      [[ -f "${f}" ]] || continue
      [[ "$(basename "${f}")" == *.dockerignore ]] && continue
      has_df=1
      break
    done
    [[ "${has_df}" -eq 1 ]] || continue

    printf '%s\0' "${dir}"
  done < <(find "${DOCKER_DIR}" -mindepth 2 -maxdepth 2 -type d -print0 | sort -z)
}

list_dockerfiles() {
  local dir="$1"
  local f
  # Emit real Dockerfiles only — skip Dockerfile.dockerignore and friends.
  while IFS= read -r -d '' f; do
    [[ "$(basename "${f}")" == *.dockerignore ]] && continue
    printf '%s\0' "${f}"
  done < <(find "${dir}" -maxdepth 1 -type f \( -name 'Dockerfile' -o -name 'Dockerfile.*' \) -print0 | sort -z)
}

deploy_version_dir() {
  local dir="$1"
  local script="${dir}/publish.sh"
  local dockerfile

  if [[ -f "${script}" ]]; then
    log "delegating → ${script#"${ROOT}"/}"
    chmod +x "${script}" 2>/dev/null || true
    DOCKER_USER="${DOCKER_USER}" IMAGE_REPO="${IMAGE_REPO}" PLATFORMS="${PLATFORMS}" \
      BUILDER="${BUILDER}" BINOPT_IMAGE="${BINOPT_IMAGE}" "${script}" "${EXTRA_ARGS[@]}"
    return 0
  fi

  while IFS= read -r -d '' dockerfile; do
    [[ "$(basename "${dockerfile}")" == "Dockerfile.app" ]] && continue
    [[ "$(basename "${dockerfile}")" == *.dockerignore ]] && continue
    # --latest publishes only the base image that receives :latest.
    if [[ "${LATEST_ONLY}" == true && "$(basename "${dockerfile}")" != "Dockerfile" ]]; then
      continue
    fi
    deploy_dockerfile "${dockerfile}"
  done < <(list_dockerfiles "${dir}")
}

# Run up to $1 background workers over the remaining args (version dirs).
# Worker pool sized like Go goroutines + GOMAXPROCS — one slot per CPU by default.
deploy_parallel() {
  local max_jobs="$1"
  shift
  local dir fails=0 active=0

  [[ "${max_jobs}" -ge 1 ]] || max_jobs=1
  log "multithread: ${max_jobs} worker(s) (cpus=$(cpu_count))"

  for dir in "$@"; do
    while (( active >= max_jobs )); do
      if wait -n; then
        :
      else
        fails=$((fails + 1))
        log "failed: a parallel build exited non-zero"
      fi
      active=$((active - 1))
    done
    deploy_version_dir "${dir}" &
    active=$((active + 1))
  done

  while (( active > 0 )); do
    if wait -n; then
      :
    else
      fails=$((fails + 1))
      log "failed: a parallel build exited non-zero"
    fi
    active=$((active - 1))
  done

  if [[ "${fails}" -gt 0 ]]; then
    die "${fails} parallel build(s) failed"
  fi
}

github_release() {
  local script="${ROOT}/scripts/release-local.sh"
  local next current
  local -a args=()

  [[ -x "${script}" || -f "${script}" ]] || die "release script not found: ${script}"

  if [[ "${DOCKER_ONLY_FLAG}" == true ]]; then
    die "--github-release publishes binaries; do not combine it with Docker image options"
  fi

  # Default invocation bumps patch and pushes the release tag.
  if [[ "${RELEASE_BUMP_SET}" != true ]]; then
    RELEASE_BUMP="patch"
  fi

  if [[ "${RELEASE_BUMP}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    next="${RELEASE_BUMP}"
  else
    next="$("${ROOT}/scripts/bump-version.sh" "${RELEASE_BUMP}")"
  fi
  current="$(git -C "${ROOT}" describe --tags --abbrev=0 --match='v*' 2>/dev/null || echo 'v0.0.0')"

  log "github release"
  log "  current: ${current}"
  log "  next:    ${next}"
  log "  bump:    ${RELEASE_BUMP}"
  log "  push:    ${DO_PUSH}"
  log "  publish: $([[ "${SNAPSHOT}" == true ]] && echo 'snapshot only' || echo 'GitHub Release')"

  if [[ "${DRY_RUN}" == true ]]; then
    log "dry-run: no tag, no GoReleaser publish"
    local -a preview=("${script}" "${RELEASE_BUMP}")
    [[ "${RELEASE_YES}" == true ]] && preview+=(--yes)
    [[ "${DO_PUSH}" != true ]] && preview+=(--no-push)
    [[ "${SKIP_BREW}" == true ]] && preview+=(--skip-brew)
    [[ "${SNAPSHOT}" == true ]] && preview+=(--snapshot)
    printf '+'
    printf ' %q' "${preview[@]}"
    printf '\n'
    if [[ "${DO_PUSH}" == true && "${SNAPSHOT}" != true ]]; then
      printf '+ git push origin HEAD\n'
      printf '+ git push origin refs/tags/%q\n' "${next}"
    fi
    return 0
  fi

  command -v goreleaser >/dev/null 2>&1 || die "goreleaser not found in PATH"
  command -v go >/dev/null 2>&1 || die "go not found in PATH"
  command -v pnpm >/dev/null 2>&1 || die "pnpm not found in PATH"

  args=("${RELEASE_BUMP}")
  [[ "${RELEASE_YES}" == true ]] && args+=(--yes)
  [[ "${DO_PUSH}" != true ]] && args+=(--no-push)
  [[ "${SKIP_BREW}" == true ]] && args+=(--skip-brew)
  [[ "${SNAPSHOT}" == true ]] && args+=(--snapshot)

  log "running ${script#"${ROOT}"/} ${args[*]}"
  bash "${script}" "${args[@]}"

  if [[ "${SNAPSHOT}" == true || "${DO_PUSH}" != true ]]; then
    return 0
  fi

  local tag branch
  tag="$(git -C "${ROOT}" describe --tags --abbrev=0 --match='v*')"
  branch="$(git -C "${ROOT}" rev-parse --abbrev-ref HEAD)"
  log "pushing ${branch} and tag ${tag}"
  if [[ "${branch}" == "HEAD" ]]; then
    git -C "${ROOT}" push origin "refs/tags/${tag}"
  else
    git -C "${ROOT}" push origin "${branch}"
    git -C "${ROOT}" push origin "refs/tags/${tag}"
  fi
  git -C "${ROOT}" ls-remote --exit-code --tags origin "refs/tags/${tag}" >/dev/null \
    || die "tag ${tag} was not pushed to origin"
  log "pushed ${tag}"
}

main() {
  local dir count=0
  local -a dirs=()

  log "docker root: ${DOCKER_DIR}"
  log "image repo:  ${IMAGE_REPO}"
  log "binopt:      ${BINOPT_IMAGE} (manual — not built by deploy)"
  log "platforms:   ${PLATFORMS}"
  log "push:        ${DO_PUSH}"
  if [[ "${MULTITHREAD}" == true && "${LIST_ONLY}" != true ]]; then
    log "parallel:    ${JOBS} job(s)"
  fi
  if [[ -n "${FILTER_OS}" ]]; then
    log "filter:      ${FILTER_OS}${FILTER_VERSION:+/${FILTER_VERSION}}"
  fi
  if [[ "${LATEST_ONLY}" == true ]]; then
    log "latest only: ${IMAGE_REPO}:${LATEST_OS}-${LATEST_VERSION} + $(latest_tag)"
  fi

  if [[ "${LIST_ONLY}" != true ]]; then
    ensure_builder
  fi

  while IFS= read -r -d '' dir; do
    dirs+=("${dir}")
  done < <(discover_version_dirs)

  count="${#dirs[@]}"
  if [[ "${count}" -eq 0 ]]; then
    die "no version dirs with Dockerfile under ${DOCKER_DIR}${FILTER_OS:+ (filter: ${FILTER_OS}${FILTER_VERSION:+/${FILTER_VERSION}})}"
  fi

  if [[ "${LIST_ONLY}" == true ]]; then
    for dir in "${dirs[@]}"; do
      deploy_version_dir "${dir}"
    done
    log "listed ${count} version dir(s)"
  elif [[ "${MULTITHREAD}" == true ]]; then
    deploy_parallel "${JOBS}" "${dirs[@]}"
    log "done (${count} version dir(s), ${JOBS} parallel worker(s))"
  else
    for dir in "${dirs[@]}"; do
      deploy_version_dir "${dir}"
    done
    log "done (${count} version dir(s))"
  fi
}

if [[ "${GITHUB_RELEASE}" == true ]]; then
  github_release
  exit 0
fi

main
