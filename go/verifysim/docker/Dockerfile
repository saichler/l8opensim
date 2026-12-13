# verifysim image: the static verifysim binary.
# Build with ../build.sh (it compiles the binary first).
FROM alpine:3.22
RUN addgroup -S verifysim && adduser -S -G verifysim verifysim
WORKDIR /verifysim
COPY verifysim /verifysim/verifysim
RUN chown -R verifysim:verifysim /verifysim
USER verifysim
EXPOSE 8080
ENTRYPOINT ["/verifysim/verifysim", "serve"]
CMD ["-listen", ":8080"]
