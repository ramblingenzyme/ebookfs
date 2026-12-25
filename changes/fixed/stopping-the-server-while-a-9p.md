---
bump: patch
---
Stopping the server while a 9P client is connected no longer takes 10 seconds and exits with an error. It finishes the requests in progress and closes the connection.
