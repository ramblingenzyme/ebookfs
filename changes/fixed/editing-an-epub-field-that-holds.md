---
bump: patch
---
Editing an epub field that holds an XML comment no longer leaves the old text behind, so setting the title to "New" reads back as "New" rather than "NewOld". The NCX title and authors had the same fault.
