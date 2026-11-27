FROM golang:1.26-bookworm

LABEL com.prairielearn.workspace.port="8088" \
      com.prairielearn.workspace.rewrite-url="true" \
      com.prairielearn.workspace.home="/home/student"

ENV HOME=/home/student GOCACHE=/tmp/consensus-go-cache CGO_ENABLED=0 GOTOOLCHAIN=local
RUN groupadd -g 1001 student && useradd -m -u 1001 -g student student
WORKDIR /opt/consensus-lab
COPY go.mod main.go ./
COPY worker ./worker
COPY web ./web
RUN go build -trimpath -o /usr/local/bin/consensus-lab . \
    && go build -trimpath -o /tmp/consensus-worker ./worker \
    && rm /tmp/consensus-worker \
    && chown -R 1001:1001 /tmp/consensus-go-cache
USER 1001:1001
EXPOSE 8088
ENTRYPOINT ["/usr/local/bin/consensus-lab", "-addr", "0.0.0.0:8088", "-drafts", "/home/student/consensus-drafts.json"]
