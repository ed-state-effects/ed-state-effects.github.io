document.addEventListener('DOMContentLoaded', () => {
    document.querySelectorAll('table.js-datatable').forEach(table => {
        new DataTable(table, {
            pageLength: 25,
            lengthMenu: [10, 25, 50, 100],
            paging: false,
            searching: true,
            ordering: true,
            info: true,
            autoWidth: false,
            order: [],
            language: {
                search: 'Filter:',
                lengthMenu: 'Show _MENU_ entries',
                info: 'Showing _START_ to _END_ of _TOTAL_ entries',
                infoEmpty: 'No entries available',
                zeroRecords: 'No matching records found'
            }
        });
    });
});