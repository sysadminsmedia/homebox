FROM mcr.microsoft.com/devcontainers/typescript-node:24-bookworm

RUN sh -c "$(curl --location https://taskfile.dev/install.sh)" -- -d -b ~/.local/bin

# Rust builds the label printing WASM (ptouch-wasm)
USER node
RUN curl -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain none
ENV PATH="/home/node/.cargo/bin:${PATH}"
USER root
