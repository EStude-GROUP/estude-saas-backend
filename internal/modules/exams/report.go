package exams

import (
	"context"
	"github.com/EStude-IUH/estude-backend/internal/modules/identity"
	"github.com/EStude-IUH/estude-backend/internal/platform/tenancy"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"math"
	"sort"
	"strings"
)

func rounded(v float64) float64 { return math.Round(v*100) / 100 }
func mean(rows []float64) any {
	if len(rows) == 0 {
		return nil
	}
	v := 0.0
	for _, n := range rows {
		v += n
	}
	return rounded(v / float64(len(rows)))
}
func median(rows []float64) any {
	if len(rows) == 0 {
		return nil
	}
	r := append([]float64{}, rows...)
	sort.Float64s(r)
	i := len(r) / 2
	if len(r)%2 == 1 {
		return rounded(r[i])
	}
	return rounded((r[i-1] + r[i]) / 2)
}
func correlation(pairs [][2]float64) *float64 {
	if len(pairs) < 10 {
		return nil
	}
	x, y := 0.0, 0.0
	for _, p := range pairs {
		x += p[0]
		y += p[1]
	}
	x /= float64(len(pairs))
	y /= float64(len(pairs))
	xx, yy, xy := 0.0, 0.0, 0.0
	for _, p := range pairs {
		dx, dy := p[0]-x, p[1]-y
		xx += dx * dx
		yy += dy * dy
		xy += dx * dy
	}
	if xx <= 0 || yy <= 0 {
		return nil
	}
	v := rounded(xy / math.Sqrt(xx*yy))
	return &v
}
func answerFor(a Attempt, id uuid.UUID) Answer {
	for _, r := range a.Answers {
		if r.QuestionID == id {
			return r
		}
	}
	return Answer{SelectedOptionIDs: []string{}}
}
func topicKey(q Question) string {
	if q.TopicID != nil {
		return q.TopicID.String()
	}
	return q.TopicName
}
func topicID(q Question) string {
	if q.TopicID != nil {
		return q.TopicID.String()
	}
	return ""
}

type topicStat struct {
	Question                                        Question
	Count, Answered, Correct, Incorrect, Unanswered int
	IDs                                             map[uuid.UUID]bool
	Questions                                       map[uuid.UUID]bool
}

func (s *Service) Report(ctx context.Context, t tenancy.Tenant, p identity.Principal, id uuid.UUID) (map[string]any, error) {
	out := map[string]any{}
	e := s.within(ctx, t, p, true, "exams.submissions", func(tx *gorm.DB, p identity.Principal) error { var e error; out, e = s.reportTx(tx, p, id); return e })
	return out, e
}

// reportTx is shared by the HTTP report and the AI source projection; all report
// selection/scoring policy stays owned by Exams.
func (s *Service) reportTx(tx *gorm.DB, p identity.Principal, id uuid.UUID) (out map[string]any, result error) {
	result = func() error {
		v, e := load(tx, id)
		if e != nil {
			return e
		}
		if _, e = s.teacher(tx, p, v, "READ"); e != nil {
			return e
		}
		var attempts []Attempt
		if e = tx.Where("exam_id=?", id).Order("started_at DESC,id DESC").Find(&attempts).Error; e != nil {
			return e
		}
		for i := range attempts {
			if attempts[i].Status == "IN_PROGRESS" && !s.now().Before(attempts[i].ExpiresAt) && s.expiredContinuation(tx, v, attempts[i]) == nil {
				if e = s.finalizeTx(tx, v, &attempts[i], nil, uuid.Nil); e != nil {
					return e
				}
			}
		}
		var recipients []Recipient
		if e = tx.Where("exam_id=?", id).Order("student_code,student_id").Find(&recipients).Error; e != nil {
			return e
		}
		qs, e := decodeQuestions(v.Questions)
		if e != nil {
			return e
		}
		photos, e := answeredByPhoto(tx, id)
		if e != nil {
			return e
		}
		selected := map[uuid.UUID]Attempt{}
		students := []map[string]any{}
		scores, percentages, durations := []float64{}, []float64{}, []float64{}
		summary := map[string]any{}
		counts := map[string]int{"enrolledStudentCount": len(recipients), "uniqueAttemptedStudentCount": 0, "totalAttemptCount": len(attempts), "notStartedCount": 0, "inProgressStudentCount": 0, "submittedStudentCount": 0, "finalizedStudentCount": 0, "publishedStudentCount": 0, "selectedSubmittedAttemptCount": 0, "ungradedSubmittedAttemptCount": 0}
		topicSupport := map[string]map[uuid.UUID]bool{}
		for _, r := range recipients {
			own := []Attempt{}
			submitted := []Attempt{}
			var current *Attempt
			for i := range attempts {
				a := attempts[i]
				if a.StudentID == r.StudentID {
					own = append(own, a)
					if a.Status == "SUBMITTED" {
						submitted = append(submitted, a)
					} else if current == nil {
						copy := a
						current = &copy
					}
				}
			}
			best := bestAttempt(own)
			display := best
			if display == nil && len(submitted) > 0 {
				display = &submitted[0]
			}
			if display == nil {
				display = current
			}
			state := "NOT_STARTED"
			if len(submitted) > 0 {
				state = "SUBMITTED"
			} else if current != nil {
				state = "IN_PROGRESS"
			}
			if len(own) > 0 {
				counts["uniqueAttemptedStudentCount"]++
			}
			if best != nil {
				counts["finalizedStudentCount"]++
				selected[r.StudentID] = *best
			}
			switch state {
			case "NOT_STARTED":
				counts["notStartedCount"]++
			case "IN_PROGRESS":
				counts["inProgressStudentCount"]++
			case "SUBMITTED":
				counts["submittedStudentCount"]++
				counts["selectedSubmittedAttemptCount"]++
			}
			var pubCount int64
			if e = tx.Model(&Publication{}).Where("exam_id=? AND student_id=?", id, r.StudentID).Count(&pubCount).Error; e != nil {
				return e
			}
			if pubCount > 0 {
				counts["publishedStudentCount"]++
			}
			var projected any
			needs := false
			personalTopics := []map[string]any{}
			names := []string{}
			if display != nil {
				partial := best == nil
				var percent any
				var score any
				if !partial && display.Score != nil {
					score = *display.Score
					scores = append(scores, *display.Score)
					n := rounded(*display.Score / display.MaxScore * 100)
					percent = n
					percentages = append(percentages, n)
					needs = n < 60
				}
				var subtotal any
				if partial && display.Status == "SUBMITTED" {
					subtotal = display.Score
					counts["ungradedSubmittedAttemptCount"]++
				}
				pendingPoints := 0.0
				dqs, e := decodeQuestions(display.QuestionSnapshot)
				if e != nil {
					return e
				}
				for _, q := range dqs {
					if q.Type == "ESSAY" && q.FaultPolicy == "" {
						graded := false
						for _, g := range display.ManualGrades {
							graded = graded || g.QuestionID == q.QuestionID
						}
						if !graded {
							pendingPoints += q.Points
						}
					}
				}
				if display.DurationSeconds != nil && display.Status == "SUBMITTED" {
					durations = append(durations, float64(*display.DurationSeconds))
				}
				gradeStatus := "COMPLETE"
				if partial {
					gradeStatus = "PARTIAL"
				}
				projected = map[string]any{"id": display.ID, "status": display.Status, "startedAt": display.StartedAt, "submittedAt": display.SubmittedAt, "score": score, "autoScoredSubtotal": subtotal, "maxScore": display.MaxScore, "percentage": percent, "durationSeconds": display.DurationSeconds, "gradingStatus": gradeStatus, "published": pubCount > 0, "scoredPointsPossible": display.MaxScore - pendingPoints, "ungradedPointsPossible": pendingPoints}
				if best != nil {
					ts := map[string]*topicStat{}
					for _, q := range dqs {
						if q.Type == "ESSAY" || q.FaultPolicy != "" {
							continue
						}
						key := topicKey(q)
						if ts[key] == nil {
							ts[key] = &topicStat{Question: q}
						}
						ts[key].Count++
						if fullyCorrect(q, answerFor(*best, q.QuestionID)) {
							ts[key].Correct++
						}
					}
					keys := []string{}
					for key := range ts {
						keys = append(keys, key)
					}
					sort.Strings(keys)
					for _, key := range keys {
						st := ts[key]
						accuracy := rounded(float64(st.Correct) / float64(st.Count) * 100)
						personalTopics = append(personalTopics, map[string]any{"topicId": topicID(st.Question), "topicName": st.Question.TopicName, "opportunityCount": st.Count, "correctCount": st.Correct, "accuracy": accuracy})
						if accuracy < 60 {
							names = append(names, st.Question.TopicName)
							if topicSupport[key] == nil {
								topicSupport[key] = map[uuid.UUID]bool{}
							}
							topicSupport[key][r.StudentID] = true
						}
					}
					needs = needs || len(names) > 0
				}
			}
			students = append(students, map[string]any{"id": r.StudentID, "fullName": r.StudentName, "studentCode": r.StudentCode, "avatarUrl": nil, "participationStatus": state, "attemptCount": len(own), "submittedAttemptCount": len(submitted), "selectedAttempt": projected, "topicPerformance": personalTopics, "needsSupport": needs, "supportTopicNames": names, "review": nil})
		}
		questionPerformance := []map[string]any{}
		topics := map[string]*topicStat{}
		for index, q := range qs {
			scorable := q.Type != "ESSAY" && q.FaultPolicy == ""
			opportunities, answered, correct := 0, 0, 0
			support := []uuid.UUID{}
			optionCounts := map[string]int{}
			pairs := [][2]float64{}
			for _, r := range recipients {
				student := r.StudentID
				a, ok := selected[student]
				if !ok {
					continue
				}
				snapshots, e := decodeQuestions(a.QuestionSnapshot)
				if e != nil {
					return e
				}
				var own *Question
				for i := range snapshots {
					if snapshots[i].QuestionID == q.QuestionID {
						own = &snapshots[i]
						break
					}
				}
				if own == nil {
					return conflict("Báo cáo thiếu snapshot câu hỏi")
				}
				opportunities++
				answer := answerFor(a, q.QuestionID)
				if len(answer.SelectedOptionIDs) > 0 || len(answer.FalseOptionIDs) > 0 || strings.TrimSpace(answer.EssayText) != "" || photos[[2]uuid.UUID{a.ID, q.QuestionID}] {
					answered++
				}
				for _, id := range answer.SelectedOptionIDs {
					optionCounts[id]++
				}
				if scorable {
					hit := fullyCorrect(*own, answer)
					if hit {
						correct++
					} else {
						support = append(support, student)
					}
					rest, possible := 0.0, 0.0
					for _, other := range snapshots {
						if other.QuestionID == q.QuestionID || other.Type == "ESSAY" || other.FaultPolicy != "" {
							continue
						}
						possible += other.Points
						if fullyCorrect(other, answerFor(a, other.QuestionID)) {
							rest += other.Points
						}
					}
					if possible > 0 {
						x := 0.0
						if hit {
							x = 1
						}
						pairs = append(pairs, [2]float64{x, rest / possible})
					}
				}
			}
			sort.Slice(support, func(i, j int) bool { return support[i].String() < support[j].String() })
			var accuracy any
			var correctValue, incorrect, supportCount any
			if scorable {
				correctValue = correct
				incorrect = opportunities - correct
				supportCount = len(support)
				if opportunities > 0 {
					accuracy = rounded(float64(correct) / float64(opportunities) * 100)
				}
			}
			dist := []map[string]any{}
			flags := []string{}
			low := opportunities < 10
			difficulty := "NOT_APPLICABLE"
			if n, ok := accuracy.(float64); ok {
				difficulty = "VERY_EASY"
				if n < 30 {
					difficulty = "VERY_DIFFICULT"
				} else if n < 50 {
					difficulty = "DIFFICULT"
				} else if n <= 80 {
					difficulty = "MODERATE"
				} else if n <= 90 {
					difficulty = "EASY"
				}
				if scorable && !low {
					if n < 30 {
						flags = append(flags, "TOO_DIFFICULT")
					}
					if n > 90 {
						flags = append(flags, "TOO_EASY")
					}
				}
			}
			if scorable && low {
				flags = append(flags, "LOW_SAMPLE")
			}
			corr := correlation(pairs)
			discrimination := "INSUFFICIENT_DATA"
			if corr != nil {
				discrimination = "EXCELLENT"
				if *corr < 0 {
					discrimination = "NEGATIVE"
					flags = append(flags, "NEGATIVE_DISCRIMINATION")
				} else if *corr < .2 {
					discrimination = "POOR"
					flags = append(flags, "LOW_DISCRIMINATION")
				} else if *corr < .3 {
					discrimination = "ACCEPTABLE"
				} else if *corr < .4 {
					discrimination = "GOOD"
				}
			}
			for _, option := range q.Options {
				isCorrect := false
				for _, key := range q.CorrectOptionIDs {
					isCorrect = isCorrect || key == option.ID
				}
				var functioning any
				rate := 0.0
				if opportunities > 0 {
					rate = float64(optionCounts[option.ID]) / float64(opportunities)
				}
				if scorable && !isCorrect && !low {
					functioning = rate >= .05
					if rate < .05 && !containsFlag(flags, "NON_FUNCTIONING_DISTRACTOR") {
						flags = append(flags, "NON_FUNCTIONING_DISTRACTOR")
					}
				}
				dist = append(dist, map[string]any{"optionId": option.ID, "label": option.Label, "text": option.Text, "selectedCount": optionCounts[option.ID], "selectedRate": rounded(rate * 100), "isCorrect": isCorrect, "functioningDistractor": functioning})
			}
			evidence := "LIMITED"
			if opportunities >= 20 {
				evidence = "ESTABLISHED"
			} else if !low {
				evidence = "DEVELOPING"
			}
			questionPerformance = append(questionPerformance, map[string]any{"questionId": q.QuestionID, "order": index + 1, "content": q.Content, "explanation": q.Explanation, "type": q.Type, "topicId": topicID(q), "topicName": q.TopicName, "opportunityCount": opportunities, "answeredCount": answered, "correctCount": correctValue, "incorrectCount": incorrect, "unansweredCount": opportunities - answered, "accuracy": accuracy, "supportStudentCount": supportCount, "supportStudentIds": support, "optionDistribution": dist, "itemAnalysis": map[string]any{"sampleSize": opportunities, "discriminationSampleSize": len(pairs), "discriminationMethod": "CORRECTED_ITEM_TOTAL_CORRELATION", "evidenceLevel": evidence, "difficultyLevel": difficulty, "discriminationIndex": corr, "discriminationLevel": discrimination, "flags": flags}})
			if scorable {
				key := topicKey(q)
				if topics[key] == nil {
					topics[key] = &topicStat{Question: q, IDs: map[uuid.UUID]bool{}, Questions: map[uuid.UUID]bool{}}
				}
				st := topics[key]
				st.Count += opportunities
				st.Answered += answered
				st.Correct += correct
				st.Incorrect += opportunities - correct
				st.Unanswered += opportunities - answered
				st.Questions[q.QuestionID] = true
				st.IDs = topicSupport[key]
			}
		}
		topicPerformance := []map[string]any{}
		keys := []string{}
		for key := range topics {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			st := topics[key]
			ids := []uuid.UUID{}
			for id := range st.IDs {
				ids = append(ids, id)
			}
			sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
			var accuracy any
			if st.Count > 0 {
				accuracy = rounded(float64(st.Correct) / float64(st.Count) * 100)
			}
			topicPerformance = append(topicPerformance, map[string]any{"topicId": topicID(st.Question), "topicName": st.Question.TopicName, "questionCount": len(st.Questions), "opportunityCount": st.Count, "answeredCount": st.Answered, "correctCount": st.Correct, "incorrectCount": st.Incorrect, "unansweredCount": st.Unanswered, "accuracy": accuracy, "supportStudentCount": len(ids), "supportStudentIds": ids})
		}
		for key, n := range counts {
			summary[key] = n
		}
		summary["averageScore"] = mean(scores)
		summary["medianScore"] = median(scores)
		summary["averagePercentage"] = mean(percentages)
		summary["medianPercentage"] = median(percentages)
		summary["averageDurationSeconds"] = mean(durations)
		summary["medianDurationSeconds"] = median(durations)
		if s.LearningReviewProjection != nil {
			for _, student := range students {
				id, ok := student["id"].(uuid.UUID)
				if !ok {
					return invalid("Mã học sinh không hợp lệ")
				}
				review, e := s.LearningReviewProjection(tx, v.ID, id, true)
				if e != nil {
					return e
				}
				student["review"] = review
			}
		}

		out = map[string]any{"generatedAt": s.now(), "policy": map[string]any{"enrollmentScope": "PUBLISHED_AUDIENCE_SNAPSHOT", "audienceProvenance": "SNAPSHOT", "selectedAttemptRule": "HIGHEST_FINALIZED", "activeAttemptFallback": "LATEST_IN_PROGRESS_FOR_DISPLAY_ONLY", "supportThresholdPercent": 60, "note": "Mỗi học sinh đóng góp lượt có tỷ lệ điểm cao nhất đã chấm xong; bài chưa hoàn tất chỉ để theo dõi."}, "summary": summary, "students": students, "questionPerformance": questionPerformance, "topicPerformance": topicPerformance}
		return nil
	}()
	return out, result
}
func containsFlag(flags []string, s string) bool {
	for _, f := range flags {
		if f == s {
			return true
		}
	}
	return false
}
