# llmsim image: the static llmsim binary, its profiles and recorded cassettes.
# Build with ./build.sh (it compiles the binary first).
FROM alpine:3.22
WORKDIR /llmsim
COPY llmsim /llmsim/llmsim
COPY profiles /llmsim/profiles
COPY recorded /llmsim/scenarios/recorded
EXPOSE 9080
ENTRYPOINT ["/llmsim/llmsim", "serve"]
