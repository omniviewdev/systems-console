package files

const (
	minimumPaneWidth             = 26
	minimumPaneHeight            = 5
	paneChromeLines              = 2
	paneBorderLines              = 2
	paneGap                      = 1
	splitPaneWidth               = 68
	navigatorPaneWidth           = 110
	navigatorWidth               = 18
	minimumDetailWidth           = 26
	maximumDetailWidth           = 192
	detailWidthNumerator         = 2
	detailWidthDivisor           = 5
	minimumSplitBodyHeight       = 8
	minimumStackedPaneWidth      = 32
	minimumStackedBodyHeight     = 10
	minimumStackedDetailHeight   = 5
	stackedHeightDivisor         = 3
	expandedSelectionHeight      = 8
	minimumExpandedPreviewHeight = 4
	toolbarStateWidthDivisor     = 2
	toolbarSectionGap            = 2
	stackedDetailHeight          = 7
	metadataSummaryLines         = 4
	previewHeaderLines           = 2
	previewBadgeCapacity         = 4
	rootAccessColumnWidth        = 12
	rootReadColumnWidth          = 8
	entryTypeColumnWidth         = 9
	entrySizeColumnWidth         = 8
	hexMaximumLineBytes          = 16
	hexFixedCells                = 6
	hexCellsPerByte              = 4
	minimumHexOffsetDigits       = 8
	hexDigitBits                 = 4
	quoteDelimiterBytes          = 2
	keyPreviewPageUp             = "ctrl+pgup"
)

type paneLayout struct {
	bodyHeight   int
	navigator    int
	listWidth    int
	listHeight   int
	detailWidth  int
	detailHeight int
}

func (model *Model) dimensions() paneLayout {
	bodyHeight := max(0, model.height-paneChromeLines)
	layout := paneLayout{
		bodyHeight: bodyHeight, listWidth: model.width, listHeight: bodyHeight,
	}
	if model.width >= splitPaneWidth && bodyHeight >= minimumSplitBodyHeight {
		available := model.width
		if !model.picker && model.width >= navigatorPaneWidth {
			layout.navigator = navigatorWidth
			available -= navigatorWidth + paneGap
		}
		layout.detailWidth = min(maximumDetailWidth,
			max(minimumDetailWidth, available*detailWidthNumerator/detailWidthDivisor))
		layout.detailHeight = bodyHeight
		layout.listWidth = available - layout.detailWidth - paneGap
	} else if model.width >= minimumStackedPaneWidth && bodyHeight >= minimumStackedBodyHeight {
		layout.detailWidth = model.width
		layout.detailHeight = min(stackedDetailHeight, max(minimumStackedDetailHeight, bodyHeight/stackedHeightDivisor))
		layout.listHeight -= layout.detailHeight
	}
	return layout
}

func previewHeaderHeight(height int) int {
	if height < minimumExpandedPreviewHeight {
		return min(1, max(0, height))
	}
	return previewHeaderLines
}
