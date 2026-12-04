document.addEventListener('DOMContentLoaded', () => {
    const search = document.querySelector('#commodity-search');
    const list = document.querySelector('#commodity-list');
    const count = document.querySelector('#commodity-count');
    const empty = document.querySelector('#commodity-empty');

    if (!search || !list) {
        return;
    }

    const items = [...list.querySelectorAll('li')];
    const total = items.length;

    function filterCommodities() {
        const query = search.value.trim().toLowerCase();
        let visible = 0;

        items.forEach(item => {
            const matches = item.dataset.name.includes(query);

            item.hidden = !matches;

            if (matches) {
                visible++;
            }
        });

        count.textContent = `Showing ${visible} of ${total} commodities`;
        empty.hidden = visible !== 0;
    }

    search.addEventListener('input', filterCommodities);
    filterCommodities();
});
