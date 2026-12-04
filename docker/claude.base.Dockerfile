FROM ctgbot-go-node-python-base:latest

ENV DEBIAN_FRONTEND=noninteractive

# Runtime libraries only; the browser remains a separately managed artifact.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        libglib2.0-0 \
        libnspr4 \
        libnss3 \
        libatk1.0-0 \
        libatk-bridge2.0-0 \
        libatspi2.0-0 \
        libdbus-1-3 \
        libcups2 \
        libxcb1 \
        libxkbcommon0 \
        libasound2 \
        libgbm1 \
        libx11-6 \
        libxext6 \
        libxcomposite1 \
        libxdamage1 \
        libxfixes3 \
        libxrandr2 \
        libcairo2 \
        libpango-1.0-0 \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

RUN npm install -g @anthropic-ai/claude-code \
    && claude --version

WORKDIR /workspace
CMD ["tail", "-f", "/dev/null"]
