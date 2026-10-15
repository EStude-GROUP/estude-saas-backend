# AI Study Coach foundation migration

This foundation intentionally uses an additive MongoDB rollout. It does not rename or delete any
legacy field or collection.

## Release order

1. Deploy the schema and application code with nullable discriminator/ownership fields on existing
   collections.
2. Run `npm run study-coach:backfill` without arguments. This is a read-only dry run and reports the
   legacy records that need normalization.
3. Investigate any `LearningMaterial` that has neither `teacherId` nor `ownerId`. Do not delete or
   invent an owner.
4. Apply the backfill explicitly with `npm run study-coach:backfill -- --apply`.
5. Run the dry run again and require every reported count to be zero.
6. Only then consider making `kind`, `origin`, `ownerId`, `purpose`, or version fields required in a
   later release.

## Compatibility rules

- A legacy Exam with no `kind` is treated as `ASSIGNED_EXAM`.
- Existing Exam HTTP endpoints exclude `STUDY_COACH`; their teacher/class/schedule behavior remains
  unchanged.
- A legacy Question with no `origin` is backfilled to `MANUAL`, or `TEACHER_AI` when
  `generatedByAi=true`.
- Existing teacher material writes now populate both `teacherId` and the generic owner fields.
- `StudyAnalysis` keeps its required attempt/exam/class/subject fields in this release. Document-level
  insights must not be persisted until a later backfill introduces a safe scope key and those legacy
  fields can be optionalized without creating a nullable unique-index conflict.

## Index safety

The backfill does not delete records. Do not use `prisma db push` for deployment. Follow the
controlled semantic audit and migration procedure in `docs/study-coach-database-migration.md`.
