package questiontool

import corequestion "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"

// Status represents whether the user responded or declined.
type Status = corequestion.Status

const (
	// StatusAnswered indicates the user provided an answer.
	StatusAnswered = corequestion.StatusAnswered
	// StatusDeclined indicates the prompt was dismissed or declined.
	StatusDeclined = corequestion.StatusDeclined
)

// QuestionItem defines a single question in an interview round or question batch.
type QuestionItem = corequestion.QuestionItem

// Request defines the input parameters for asking a question or a batch of questions.
type Request = corequestion.Request

// AnswerItem represents the answer to a single question in a multi-question round.
type AnswerItem = corequestion.AnswerItem

// Response holds the outcome of asking the user a question or batch of questions.
type Response = corequestion.Response

// Prompter delivers an interactive question request to the UI and waits for the response.
type Prompter = corequestion.Prompter
