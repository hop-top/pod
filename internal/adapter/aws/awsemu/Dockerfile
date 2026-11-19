# Self-built image for the aws-emulator integration harness; the
# vendor publishes none. Build args select the pinned release and the
# package architecture matching the Docker daemon.
FROM public.ecr.aws/amazonlinux/amazonlinux:2023-minimal
ARG EMULATOR_VERSION
ARG ARCH
ADD https://downloads.aws.com/aws-emulator/packages/aws-emulator/LTS/aws-emulator-${EMULATOR_VERSION}-1-${ARCH}.rpm /tmp/aws-emulator.rpm
RUN rpm -i /tmp/aws-emulator.rpm \
 && rm /tmp/aws-emulator.rpm \
 && microdnf install -y awscli-2 \
 && microdnf clean all \
 && mkdir -p /home/emulator \
 && chown 1000:1000 /home/emulator
USER 1000
ENV HOME=/home/emulator \
    EMULATOR_TELEMETRY=off
CMD ["aws-emulator", "-p", "9297", "--telemetry", "off"]
