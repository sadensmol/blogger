package controllerslack

import (
	"context"
	"strconv"

	"github.com/rs/zerolog/log"
	"github.com/slack-go/slack"

	controllertext "github.com/sadensmol/blogger/internal/controller/text"
	"github.com/sadensmol/blogger/internal/domain"
	"github.com/sadensmol/blogger/internal/slackpost"
)

const alreadyInListText = "Already in the list."

// BlockActions takes a button click after the ack; it trusts only the proposal or article id from slack.
func (h *Handler) BlockActions(ctx context.Context, cb slack.InteractionCallback) {
	if cb.User.ID != h.ownerID || cb.Channel.ID != h.channelID {
		log.Ctx(ctx).Info().Msgf("ignored a click of user %s in %s", cb.User.ID, cb.Channel.ID)
		return
	}
	for _, action := range cb.ActionCallback.BlockActions {
		if action == nil || action.ActionID != slackpost.AddBlogAction && action.ActionID != slackpost.AddArticleBlogAction {
			continue
		}
		id, err := strconv.ParseInt(action.Value, 10, 64)
		if err != nil {
			log.Ctx(ctx).Warn().Err(err).Msgf("ignored a %s click with value %q", action.ActionID, action.Value)
			continue
		}
		if action.ActionID == slackpost.AddArticleBlogAction {
			h.addArticleBlogLater(cb.ResponseURL, domain.ArticleID(id))
			continue
		}
		h.addProposalLater(cb.ResponseURL, domain.ProposalID(id))
	}
}

// addArticleBlogLater adds the blog of a posted article and answers the owner privately; the button stays.
func (h *Handler) addArticleBlogLater(responseURL string, id domain.ArticleID) {
	h.pending.Go(func() {
		ctx, cancel := context.WithTimeout(h.background, addTimeout)
		defer cancel()

		text := h.addArticleBlog(ctx, id)
		if err := h.poster.Reply(ctx, responseURL, slackpost.Escape(text)); err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("cannot answer the add-blog click on article %d", id)
		}
	})
}

func (h *Handler) addArticleBlog(ctx context.Context, id domain.ArticleID) string {
	article, err := h.articles.Find(ctx, id)
	if err != nil {
		log.Ctx(ctx).Error().Err(err).Msgf("add-blog click on article %d failed", id)
		return controllertext.Failed
	}
	src, err := h.sources.AddBlogOf(ctx, article.URL)
	if err == nil {
		log.Ctx(ctx).Info().Msgf("add-blog click on article %d added blog %d %s", id, src.ID, src.SiteURL)
		return controllertext.SourceAdded(src)
	}
	text, known := controllertext.AddFailed(err, string(article.URL))
	if !known {
		log.Ctx(ctx).Error().Err(err).Msgf("add-blog click on article %d failed", id)
		return controllertext.Failed
	}
	return text
}

func (h *Handler) addProposalLater(responseURL string, id domain.ProposalID) {
	h.pending.Go(func() {
		ctx, cancel := context.WithTimeout(h.background, addTimeout)
		defer cancel()

		added, err := h.suggest.Add(ctx, id)
		if err == nil && added {
			return
		}
		text := alreadyInListText
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("add click on proposal %d failed", id)
			text = controllertext.Failed
		}
		if err := h.poster.Reply(ctx, responseURL, text); err != nil {
			log.Ctx(ctx).Error().Err(err).Msgf("cannot answer the add click on proposal %d", id)
		}
	})
}
