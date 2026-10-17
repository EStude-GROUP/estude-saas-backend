#!/usr/bin/env bash
set -uo pipefail
cd "$(dirname "$0")/../.."
check_root="$PWD"
check_name="${1:?check name required}"
check_dir="${ESTUDE_G09_EVIDENCE_DIR:-/tmp/estude-g09-evidence}"
mkdir -p "$check_dir"
(
 set -e
 case "$check_name" in
 go-checks)
  test -z "$(gofmt -l cmd internal migrations tests)"
  node --check scripts/g02/browser.cjs
  node --check scripts/g03/browser.cjs
  node --check scripts/g04/browser.cjs
  node --check scripts/g05/browser.cjs
  node --check scripts/g06/browser.cjs
  node --check scripts/g07/browser.cjs
  node --check scripts/g08/browser.cjs
  node --check scripts/g09/browser.cjs
  go vet ./...
  go test -race -count=1 ./...
  go build ./cmd/...
  ;;
 integration) bash scripts/test-g09.sh ;;
 final-api) ESTUDE_TEST_RUN=TestG09 bash scripts/test-g01.sh ;;
 docker-build) docker build -t estude-go:local . ;;
 container-smoke) bash scripts/smoke-container.sh ;;
 frontend-unit) cd ../estude-frontend; node --test --test-concurrency=2 tests/*.test.cjs ;;
 frontend-build)
  cd ../estude-frontend
  check_frontend_backup="$(mktemp -d)"
  cp tsconfig.json next-env.d.ts "$check_frontend_backup/"
  trap 'cp "$check_frontend_backup/tsconfig.json" tsconfig.json; cp "$check_frontend_backup/next-env.d.ts" next-env.d.ts; rm -rf "$check_frontend_backup"' EXIT
  NEXT_PUBLIC_API_URL=/api/v1 NEXT_PUBLIC_AUTH_PORTAL= ESTUDE_APP_ROLE= NEXT_DIST_DIR=.next npm run build
  ;;
 frontend-lint) cd ../estude-frontend; ./node_modules/.bin/eslint lib/go-chat-socket.ts lib/permissions.ts components/admin/engagement-settings.tsx components/class-chat/class-chat-panel.tsx components/student/student-shell.tsx components/student/student-calendar-panel.tsx components/student/student-calendar-page.tsx components/teacher/teacher-settings-page.tsx components/assessment/assessment-shell.tsx components/assessment/exam-pages.tsx components/assessment/student-exam-pages.tsx components/assessment/exam-detail-tabs.tsx components/assessment/exam-results-overview.tsx components/assessment/submissions-page.tsx components/ui/form-control.tsx components/assessment/question-bank-page.tsx components/assessment/question-editor-page.tsx types/assessment.ts lib/assessment-api.ts components/teacher/class-learning-space.tsx components/teacher/course-content-panel.tsx components/student/learning-content-view.tsx components/student/student-course-pages.tsx components/assignments/teacher-assignment-panel.tsx components/assignments/student-assignment.tsx components/admin/class-gradebook-config.tsx components/teacher/internal-gradebook-panel.tsx components/teacher/gradebook-panel.tsx components/teacher/unified-grade-items.tsx components/teacher/teacher-progress-panel.tsx components/assessment/internal-grade-report.tsx components/assessment/official-grade-report.tsx lib/gradebook-api.ts lib/progress-api.ts types/gradebook.ts types/progress.ts ;;
 *) echo "Unknown check: $check_name" >&2; exit 2 ;;
 esac
) > "$check_dir/$check_name.txt" 2>&1
check_result=$?
printf '%s\n' "$check_result" > "$check_dir/$check_name.exit"
tail -8 "$check_dir/$check_name.txt"
exit "$check_result"
