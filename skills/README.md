# Skills

Place each ADK skill in its own immediate subdirectory:

```text
skills/
  <skill-name>/
    SKILL.md
    references/
    assets/
    scripts/
```

`SKILL.md` must contain YAML frontmatter with `name` and `description`. The
directory name must match the `name` value exactly. The filesystem source is
read dynamically, so newly added skills are visible during subsequent agent runs.
