# The Linux suite's container: a plain Debian with a non-root user whose
# home is its own. The vault and the helper are mounted at run time.
FROM debian:stable-slim
RUN useradd --create-home --uid 1000 --shell /bin/bash svalbard
USER svalbard
WORKDIR /home/svalbard
