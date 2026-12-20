---
bump: patch
---
A PDF whose XMP title is split into several `x-default` entries, as the LaTeX hyperxmp package writes a title holding commas, reports the first entry. Before, it reported the last, so `babel.pdf` from TeX Live showed "and XeLaTeX" as its title instead of "Babel".
