from parameterized import parameterized

from base import BaseTestCase, Search


class SearchProductTest(BaseTestCase):
    @parameterized.expand([
        ['f=tweets&q=nasa', 'Latest posts'],
        ['f=top&q=nasa', 'Top posts'],
        ['f=communities&q=nasa', 'Top posts'],
        ['f=communitiesLatest&q=nasa', 'Latest posts'],
        ['f=live&q=nasa', 'Latest posts'],
        ['q=space%20exploration', 'Latest posts'],
        ['q=%E6%97%A5%E6%9C%AC', 'Latest posts'],
    ])
    def test_community_post_search(self, query, label):
        self.open_nitter('search?' + query)
        self.assert_text(label, Search.tab_active)
        self.assert_text('Showing posts from communities only.', '.search-tabs + .timeline-header')
        self.assert_element('.timeline .tweet-content')
        self.assert_element_not_present('.search-panel')
        self.assert_element_not_present('.media-view-tabs')
        self.assert_element_not_present('.error-panel')

    def test_all_tabs_present(self):
        self.open_nitter('search?f=tweets&q=nasa')
        labels = [t.text.strip() for t in self.find_elements(Search.tab_item)]
        self.assert_equal(labels, ['Latest posts', 'Top posts', 'Communities'])
        for kind in ('communitiesLatest', 'communities', 'communitySearch'):
            self.assert_element(f'.tab-item a[href="?f={kind}&q=nasa"]')
        for kind in ('media', 'users', 'lists'):
            self.assert_element_not_present(f'.tab-item a[href*="f={kind}"]')

    def test_community_discovery(self):
        self.open_nitter('search?f=communitySearch&q=space')
        self.assert_text('Communities', Search.tab_active)
        self.assert_element('.timeline-item a[href^="/i/communities/"]')

    def test_show_more_preserves_kind(self):
        self.open_nitter('search?f=communitiesLatest&q=nasa')
        href = self.get_attribute('.show-more a', 'href')
        self.assert_true('f=communitiesLatest' in href and 'q=nasa' in href and 'cursor=' in href, href)

    def test_search_form_preserves_kind(self):
        self.open_nitter('search?f=top&q=nasa')
        self.assert_element_present('.search-field input[name="f"][value="top"]')

    @parameterized.expand([['NASA'], ['%40NASA'], ['NASA&f=users'], ['NASA&f=user']])
    def test_exact_handle(self, handle):
        self.open_nitter('search?q=' + handle)
        self.assert_text('@NASA', '.profile-card-username')
        self.assert_element('.timeline .tweet-content')

    @parameterized.expand([['NASA/search?q=space'], ['search?f=tweets&q=from%3ANASA+space']])
    def test_profile_search_only_returns_matching_author(self, path):
        self.open_nitter(path)
        self.assert_element('.timeline .tweet-content')
        self.assert_element_not_present('.search-tabs')
        self.assert_element_not_present('.search-panel')
        links = self.find_elements('.timeline-item a.tweet-link')
        self.assert_true(len(links) > 0)
        for link in links:
            self.assert_true('/NASA/status/' in link.get_attribute('href'))

    @parameterized.expand([['DAAC'], ['AB'], ['maxid:'], ['maxid:abc']])
    def test_garbage_cursor_no_crash(self, cursor):
        self.open_nitter(f'search?f=tweets&q=nasa&cursor={cursor}')
        self.assert_element(Search.tab_active)

    def test_no_results(self):
        self.open_nitter('search?f=tweets&q=xkqzjwv_no_results_2026')
        self.assert_text('No items found', '.timeline-none')

    @parameterized.expand([
        ['search?f=list&q=test'], ['search?f=lists&q=test&cursor=DAAC'],
        ['search?f=users&q=space%20exploration'], ['search?f=media&q=nasa'],
        ['search?f=media&q=nasa&view=grid'], ['search?f=media&q=nasa&view=spaces'],
        ['search?f=media&q=nasa&view=broadcasts'], ['search?q=nasa&f-images=on'],
        ['search?f=garbage&q=nasa'], ['search?f=%3Cscript%3E&q=nasa'],
        ['search?q=nasa&since=2020-01-01'], ['search?q=nasa&min_faves=1'],
        ['NASA/search?q=space&f-replies=on'], ['github/search?q=filter%3Aretweets'],
        ['jack/status/20/quotes'],
    ])
    def test_retired_search_rejected(self, path):
        self.open_nitter(path)
        self.assert_element('.error-panel')
        self.assert_element_not_present('.timeline-item')
        self.assert_element_not_present('.search-panel')

    def test_profile_media_still_has_all_layouts(self):
        self.open_nitter('NASA/media')
        tabs = self.find_elements('.media-view-tabs .tab-item')
        self.assert_equal([t.text.strip() for t in tabs], ['Timeline', 'Grid', 'Gallery'])
        self.open_nitter('NASA/media?view=grid')
        self.assert_element('.timeline.media-grid-view .timeline-item .attachments img')
        self.open_nitter('NASA/media?view=gallery')
        self.assert_element('.timeline.media-gallery-view .gallery-masonry')

    def test_quote_count_is_not_a_search_link(self):
        self.open_nitter('jack/status/20')
        self.assert_element('.main-tweet span.tweet-stat[title="Quote posts"]')
        self.assert_element_not_present('a[href$="/quotes"]')
        self.assert_element('.main-tweet a[href$="/retweets"]')
