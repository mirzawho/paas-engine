FROM nginx@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652
COPY startup.sh /probe-startup.sh
STOPSIGNAL SIGTERM
ENTRYPOINT ["/bin/sh", "/probe-startup.sh"]
