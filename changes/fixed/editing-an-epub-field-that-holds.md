---
bump: patch
---
Editing an epub field that holds an XML comment, such as `<dc:title><!-- x -->Old</dc:title>`, no longer leaves the old text behind. Setting the title to "New" used to read back as "NewOld". The NCX title and authors had the same fault. A field written in a CDATA section also keeps the section when edited.
