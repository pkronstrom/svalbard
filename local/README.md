User-local content: everything here except this README is gitignored, and
no svalbard command reads this folder.

    local/
      recipes/     personal or restricted recipe sidecars
      presets/     personal preset configurations
      plans/       designs, implementation plans and checkpoints
      research/    research notes
      reports/     drafts and reviews
      history/     retired records (openspec, the master plan, banner reviews)

Plans and research stay on this computer: they are working notes, not part
of the product.

To put your own files on a vault:

  One local file, copied into the vault's library/ folder:

    svalbard import manual.pdf --vault /path/to/vault --add

  Many PDFs by URL, file or folder, searchable page by page: write a
  document collection. See "Your own documents" in docs/usage.md.
