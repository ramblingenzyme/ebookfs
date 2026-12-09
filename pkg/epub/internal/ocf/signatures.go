package ocf

// SignaturesPath is the container's signatures file (§4.2.6.3.6). Nothing
// parses it; adrs/0023-refuse-signed-epub.md says why its presence alone refuses an edit.
const SignaturesPath = "META-INF/signatures.xml"
