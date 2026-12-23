`report.CSV` breaks when a field has a comma, a double quote or a line break. Quote those fields as RFC 4180 says. Fields starting with `=`, `+`, `-` or `@` must get a leading apostrophe, so a spreadsheet does not run them as a formula. Lines still end with a single newline.

Change only files in `report/`.
