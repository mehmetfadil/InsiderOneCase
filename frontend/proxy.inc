proxy_http_version 1.1;
proxy_set_header Connection "";
# With the port, as the browser sent it.
proxy_set_header Host $http_host;
# Server-sent events: pass each event on at once and keep quiet streams open.
proxy_buffering off;
proxy_read_timeout 1h;
