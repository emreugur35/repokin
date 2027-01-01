package index

import (
	"sort"
	"strings"
	"testing"

	"repokin/internal/graph"
)

// Each case is a small project. The links are written "from -> to", the symbols
// "file name first-last".
var projects = []struct {
	name  string
	files map[string]string
	links []string
	syms  []string
}{
	{"go", map[string]string{
		"go.mod":             "module example.com/shop\n\ngo 1.25\n",
		"main.go":            "package main\n\nimport (\n\t\"net/http\"\n\n\t\"example.com/shop/order\"\n)\n\nfunc main() {\n\thttp.HandleFunc(\"GET /orders/{id}\", order.Show)\n}\n",
		"order/order.go":     "package order\n\n// MaxOpen is how many orders one customer may have.\nconst MaxOpen = 5\n\ntype Order struct {\n\tID int\n}\n\nfunc (o *Order) Total() int {\n\treturn price(o.ID)\n}\n\nfunc Show() {}\n",
		"order/price.go":     "package order\n\nfunc price(id int) int { return id }\n",
		"order/other.go":     "package order\n\nfunc unrelated() {}\n",
		"order/show_test.go": "package order\n\nfunc TestShow() { Show() }\n",
	}, []string{"main.go -> order/order.go", "order/order.go -> order/price.go", "order/show_test.go -> order/order.go"},
		[]string{"order/order.go MaxOpen 4-4", "order/order.go Order 6-8", "order/order.go Total 10-12"}},
	{"python", map[string]string{
		"src/shop/__init__.py":                "from .orders import Order\n",
		"src/shop/orders.py":                  "\"\"\"Orders and their totals.\"\"\"\nfrom .prices import price\n\nMAX_OPEN = 5\n\nclass Order:\n    def total(self):\n        text = \"\"\"\ndef not_a_function():\n\"\"\"\n        return price(self)\n",
		"src/shop/prices.py":                  "def price(order):\n    return 1\n",
		"src/shop/web.py":                     "from flask import render_template\nfrom shop import Order\n\n@app.route(\"/orders/<int:id>\")\n@login_required\ndef show(id):\n    return render_template(\"orders/show.html\")\n",
		"src/shop/templates/orders/show.html": "{% extends \"base.html\" %}\n",
		"src/shop/templates/base.html":        "<html></html>\n",
	}, []string{"src/shop/orders.py -> src/shop/prices.py", "src/shop/web.py -> src/shop/orders.py", "src/shop/web.py -> src/shop/templates/orders/show.html", "src/shop/templates/orders/show.html -> src/shop/templates/base.html"},
		[]string{"src/shop/orders.py Order 6-11", "src/shop/orders.py total 7-11", "src/shop/web.py show 4-7", "src/shop/orders.py MAX_OPEN 4-4"}},
	{"java", map[string]string{
		"src/main/java/com/shop/web/OrderController.java": "package com.shop.web;\n\nimport com.shop.model.Order;\n\n@RestController\n@RequestMapping(\"/orders\")\npublic class OrderController {\n    @GetMapping(\"/{id}\")\n    public Order show(int id) {\n        return new Order(\"}\");\n    }\n}\n",
		"src/main/java/com/shop/model/Order.java":         "package com.shop.model;\n\npublic class Order extends Base {\n    static final int MAX_OPEN = 5;\n}\n",
		"src/main/java/com/shop/model/Base.java":          "package com.shop.model;\n\nabstract class Base { }\n",
	}, []string{"src/main/java/com/shop/web/OrderController.java -> src/main/java/com/shop/model/Order.java", "src/main/java/com/shop/model/Order.java -> src/main/java/com/shop/model/Base.java"},
		[]string{"src/main/java/com/shop/web/OrderController.java show 8-11"}},
	{"csharp", map[string]string{
		"Web/OrderController.cs": "using Shop.Model;\n\nnamespace Shop.Web;\n\npublic class OrderController\n{\n    public Order Show(int id)\n    {\n        return new Order();\n    }\n}\n",
		"Model/Line.cs":          "\ufeffnamespace Shop.Model;\r\n\r\npublic class Line\r\n{\r\n}\r\n",
		"Model/Order.cs":         "namespace Shop.Model\n{\n    public class Order\n    {\n        public const int MaxOpen = 5;\n        public Line First;\n    }\n}\n",
	}, []string{"Web/OrderController.cs -> Model/Order.cs", "Model/Order.cs -> Model/Line.cs"}, []string{"Web/OrderController.cs Show 7-10"}},
	{"kotlin", map[string]string{
		"app/Order.kt":  "package shop.model\n\ndata class Order(val id: Int)\n\nfun Order.total(): Int {\n    return 1\n}\n",
		"app/Screen.kt": "package shop.ui\n\nimport shop.model.Order\nimport shop.model.total\n\nfun show(o: Order) {\n    o.total()\n}\n",
	}, []string{"app/Screen.kt -> app/Order.kt"}, []string{"app/Screen.kt show 6-8"}},
	{"rust", map[string]string{
		"Cargo.toml":   "[package]\nname = \"shop\"\n",
		"src/main.rs":  "mod order;\n\nuse crate::order::Order;\n\nfn main() {\n    let o = Order { id: 1 };\n}\n",
		"src/order.rs": "/// One order.\npub struct Order {\n    pub id: u32,\n}\n\nimpl Order {\n    pub fn total(&self) -> char {\n        '}'\n    }\n}\n",
	}, []string{"src/main.rs -> src/order.rs"}, []string{"src/order.rs total 7-9"}},
	{"c", map[string]string{
		"src/order.h":   "#ifndef ORDER_H\n#define ORDER_H\nint order_total(int id);\n#endif\n",
		"src/order.c":   "#include \"order.h\"\n\nint order_total(int id) {\n  return id; /* } */\n}\n",
		"src/server.cc": "#include \"src/order.h\"\n\nnamespace shop {\nvoid Server::Run() {\n  order_total(1);\n}\n}\n",
	}, []string{"src/order.c -> src/order.h", "src/server.cc -> src/order.h"}, []string{"src/order.c order_total 3-5", "src/server.cc Run 4-6"}},
	{"ruby", map[string]string{
		"app/models/order.rb":                  "class Order < ApplicationRecord\n  MAX_OPEN = 5\n\n  def total\n    1 if id\n  end\nend\n",
		"app/controllers/orders_controller.rb": "class OrdersController < ApplicationController\n  def show\n    @order = Order.find(params[:id])\n    render \"orders/show\"\n  end\nend\n",
		"app/views/orders/show.html.erb":       "<%= @order.total %>\n",
	}, []string{"app/controllers/orders_controller.rb -> app/models/order.rb", "app/controllers/orders_controller.rb -> app/views/orders/show.html.erb"},
		[]string{"app/models/order.rb total 4-6", "app/models/order.rb Order 1-7"}},
	{"swift", map[string]string{
		"Sources/Order.swift":  "struct Order {\n    func total() -> Int {\n        return 1\n    }\n}\n",
		"Sources/Screen.swift": "final class OrderScreen {\n    let order: Order\n    func show() {\n    }\n}\n",
	}, []string{"Sources/Screen.swift -> Sources/Order.swift"}, []string{"Sources/Order.swift total 2-4"}},
	{"dart", map[string]string{
		"pubspec.yaml":    "name: shop\n",
		"lib/order.dart":  "class Order {\n  int total() {\n    return 1;\n  }\n}\n",
		"lib/screen.dart": "import 'order.dart';\n\nclass Screen {\n  final Order order;\n}\n",
	}, []string{"lib/screen.dart -> lib/order.dart"}, []string{"lib/order.dart total 2-4"}},
	{"elixir", map[string]string{
		"lib/shop/order.ex":  "defmodule Shop.Order do\n  def total(id) do\n    id\n  end\nend\n",
		"lib/shop/screen.ex": "defmodule Shop.Screen do\n  alias Shop.Order\n\n  def show(id) do\n    Order.total(id)\n  end\nend\n",
	}, []string{"lib/shop/screen.ex -> lib/shop/order.ex"}, []string{"lib/shop/order.ex total 2-4"}},
	{"vue and aliases", map[string]string{
		"web/tsconfig.json":        "{\n  // comments are allowed\n  \"compilerOptions\": { \"paths\": { \"~/*\": [\"./src/*\"] }, },\n}\n",
		"web/src/pages/Order.vue":  "<script setup lang=\"ts\">\nimport { total } from '~/lib/total'\nconst id = 1\nfunction show() {\n  return total(id)\n}\n</script>\n<template><p>x</p></template>\n",
		"web/src/lib/total.ts":     "export function total(id: number) {\n  return id\n}\n",
		"packages/ui/package.json": "{ \"name\": \"@shop/ui\", \"main\": \"index.ts\" }",
		"packages/ui/index.ts":     "export const Button = 1\n",
		"web/src/pages/Uses.tsx":   "import { Button } from '@shop/ui'\nexport const Uses = () => Button\n",
	}, []string{"web/src/pages/Order.vue -> web/src/lib/total.ts", "web/src/pages/Uses.tsx -> packages/ui/index.ts"}, []string{"web/src/pages/Order.vue show 4-6"}},
}

func project(t *testing.T, files map[string]string) *Index {
	t.Helper()
	r := repo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	for p, s := range files {
		r.write(p, s)
	}
	ix, err := Open(r.dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ix.Refresh(); err != nil {
		t.Fatal(err)
	}
	return ix
}

// A link that is not true sends the agent to the wrong file, and one wrong name
// can link a whole repository to it. These are all links of each project.
func TestOnlyTrueLinks(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		links string
	}{
		{"elixir, full module names", map[string]string{
			"lib/shop.ex":              "defmodule Shop do\nend\n",
			"lib/shop/metrics/ecto.ex": "defmodule Shop.Metrics.Ecto do\nend\n",
			"lib/shop/user.ex":         "defmodule Shop.User do\n  use Ecto.Schema\n  import Ecto.Query\n  defmodule Name do\n  end\nend\n",
			"lib/shop/web.ex":          "defmodule Shop.Web do\n  alias Shop.{User, Metrics.Ecto}\n  alias Shop.Unknown\n  def a, do: User.b(%User.Name{})\nend\n",
			"lib/shop/api.ex":          "defmodule Shop.Api do\n  alias Shop.User, as: U\n  def a, do: U.b()\nend\n",
		}, "lib/shop/api.ex -> lib/shop/user.ex, lib/shop/web.ex -> lib/shop/metrics/ecto.ex, lib/shop/web.ex -> lib/shop/user.ex"},
		{"swift, extensions and tests", map[string]string{
			"Sources/Order.swift":      "struct Order {\n}\n",
			"Sources/Order+Text.swift": "extension Order {\n  func text() -> Bool { true }\n}\n",
			"Sources/Cart.swift":       "struct Cart {\n  let order: Order\n  let open: Bool\n}\n",
			"Tests/OrderTests.swift":   "extension Bool {\n}\nstruct Cart2 {\n  let order: Order\n}\n",
			"Sources/Two.swift":        "struct Two {\n  let a: Cart2\n}\n",
		}, "Sources/Cart.swift -> Sources/Order.swift, Sources/Order+Text.swift -> Sources/Order.swift, Tests/OrderTests.swift -> Sources/Order.swift"},
		{"ruby, modules opened again", map[string]string{
			"config/initializers/console.rb": "module Rails\n  module Console\n    def admin\n    end\n  end\nend\nclass String\nend\n",
			"app/models/order.rb":            "class Order\n  LOG = Rails.logger\n  NAME = String.new\nend\n",
			"app/models/cart.rb":             "class Cart\n  def a\n    Order.new\n  end\nend\n",
		}, "app/models/cart.rb -> app/models/order.rb"},
		{"python, libraries with the name of a neighbour", map[string]string{
			"src/shop/__init__.py": "",
			"src/shop/typing.py":   "Total = int\n",
			"src/shop/app.py":      "import typing as t\nimport logging\n",
			"src/shop/logging.py":  "from .typing import Total\n",
			"scripts/run.py":       "import helper\nfrom shop.app import x\n",
			"scripts/helper.py":    "a = 1\n",
		}, "scripts/run.py -> scripts/helper.py, scripts/run.py -> src/shop/app.py, src/shop/logging.py -> src/shop/typing.py"},
		{"rust, inner modules and crate names", map[string]string{
			"crates/core/Cargo.toml":   "[package]\nname = \"shop-core\"\n\n[dependencies]\nname = \"x\"\n",
			"crates/core/src/lib.rs":   "pub mod order;\npub mod price;\n",
			"crates/core/src/order.rs": "use super::price::Price;\nuse core::fmt;\n\npub struct Order;\n\nmod tests {\n    use super::*;\n    use super::Order;\n}\n",
			"crates/core/src/price.rs": "pub struct Price;\n",
			"crates/web/Cargo.toml":    "[package]\nname = \"shop-web\"\n",
			"crates/web/src/main.rs":   "use shop_core::order::Order;\n\nfn main() {}\n",
		}, "crates/core/src/lib.rs -> crates/core/src/order.rs, crates/core/src/lib.rs -> crates/core/src/price.rs, crates/core/src/order.rs -> crates/core/src/price.rs, crates/web/src/main.rs -> crates/core/src/order.rs"},
		{"go, tests and packages with another name", map[string]string{
			"go.mod":              "module example.com/shop\n",
			"go-store/open.go":    "package store\n\nfunc Open() {}\n",
			"go-store/find.go":    "package store\n\nfunc Find() {}\n",
			"go-store/a_test.go":  "package store\n\ntype fake struct{}\n\nfunc (fake) Close() {}\n",
			"main.go":             "package main\n\nimport store \"example.com/shop/go-store\"\n\nfunc main() {\n\tstore.Open()\n\tstore.Find()\n\tvar f interface{ Close() }\n\tf.Close()\n}\n",
			"go-store/closing.go": "package store\n\nfunc b(f interface{ Close() }) { f.Close() }\n",
		}, "main.go -> go-store/find.go, main.go -> go-store/open.go"},
		{"javascript, the root, folders of routes and imports in a text", map[string]string{
			"index.js":                       "module.exports = 1\n",
			"test/app.js":                    "const shop = require('../')\n",
			"test/note.js":                   "vi.mock('../src/note.js', () => ({}))\n",
			"src/note.ts":                    "export const note = 1\n",
			"src/order.d.ts":                 "export type Order = number\n",
			"src/routes/(shop)/+server.ts":   "export const GET = 1\n",
			"src/routes/(shop)/[id]/card.ts": "import { GET } from '../+server'\nimport type { Order } from '../../../order.js'\n",
			"src/routes/+page.ts":            "import { card } from './(shop)/[id]/card.js'\nimport text from '../note.ts?raw'\n",
			"src/generate.ts":                "const example = `\nimport { note } from './note'\n`\n",
		}, "src/routes/(shop)/[id]/card.ts -> src/order.d.ts, src/routes/(shop)/[id]/card.ts -> src/routes/(shop)/+server.ts, src/routes/+page.ts -> src/note.ts, src/routes/+page.ts -> src/routes/(shop)/[id]/card.ts, test/app.js -> index.js, test/note.js -> src/note.ts"},
		{"php, class names in strings and relative to the namespace", map[string]string{
			"src/Shop.php":        "<?php\nnamespace Shop;\n\nuse Shop\\Clock\\Clock;\n\nclass Shop {\n    function a() { return new Pay\\Card(Pay\\Cash::class); }\n}\n",
			"src/Pay/Card.php":    "<?php\nnamespace Shop\\Pay;\n\nclass Card {}\n",
			"src/Pay/Cash.php":    "<?php\nnamespace Shop\\Pay;\n\nuse Shop\\Shop;\nuse Shop\\Order\\Order;\n\nclass Cash { function a(Shop $s, Order $o) {} }\n",
			"src/Order/Order.php": "<?php\nnamespace Shop\\Order;\n\nclass Order {}\n",
			"config/shop.php":     "<?php\nreturn ['a' => 'Shop\\Order\\Order', \"b\" => \"Shop\\\\Pay\\\\Card::pay\", 'c' => 'Shop\\Order\\None'];\n",
		}, "config/shop.php -> src/Order/Order.php, config/shop.php -> src/Pay/Card.php, src/Pay/Cash.php -> src/Order/Order.php, src/Pay/Cash.php -> src/Shop.php, src/Shop.php -> src/Pay/Card.php, src/Shop.php -> src/Pay/Cash.php"},
		{"python, modules and templates in strings", map[string]string{
			"shop/__init__.py":                 "",
			"shop/settings.py":                 "URLS = \"shop.orders.urls\"\nUSER = \"shop.orders.models.User\"\nNAME = \"user.email\"\nAPPS = [\"shop.orders\"]\n",
			"shop/user.py":                     "email = 1\n",
			"shop/orders/__init__.py":          "",
			"shop/orders/urls.py":              "a = 1\n",
			"shop/orders/models.py":            "class User:\n    pass\n",
			"shop/orders/views.py":             "class List:\n    template_name = \"orders/list.html\"\n    mail = text(\"mail.html\")\n",
			"shop/orders/templates/mail.html":  "hello\n",
			"user.py":                          "email = 1\n",
			"docs/app/templates/start.html":    "{% extends 'base.html' %}\n",
			"templates/base.html":              "{% load static %}<script src=\"{% static 'js/order.js' %}\"></script>\n",
			"templates/orders/list.html":       "{% extends 'base.html' %}\n",
			"templates/mails/orders/base.html": "hello\n",
			"static/js/order.js":               "go()\n",
			"tool.py":                          "page = \"start.html\"\n",
			"tests/test_orders.py":             "@patch(\"shop.orders.models.User.save\")\ndef test_a(client):\n    client.get(\"/orders\")\n",
			"tests/test_routes.py":             "@app.route(\"/orders\")\ndef orders():\n    pass\n",
		}, "docs/app/templates/start.html -> templates/base.html, shop/orders/views.py -> shop/orders/templates/mail.html, shop/orders/views.py -> templates/orders/list.html, shop/settings.py -> shop/orders/models.py, shop/settings.py -> shop/orders/urls.py, templates/base.html -> static/js/order.js, templates/orders/list.html -> templates/base.html, tests/test_orders.py -> shop/orders/models.py"},
		{"ruby, partials, associations and a class with the same name in a migration", map[string]string{
			"app/models/order_line.rb":        "class OrderLine < Base\n  belongs_to :category\nend\n",
			"app/models/category.rb":          "class Category < Base\n  has_many :order_lines, dependent: :destroy\nend\n",
			"db/migrate/1_add_category.rb":    "class AddCategory < Migration\n  class Category < Base\n  end\n\n  def up\n    Category.all\n  end\nend\n",
			"app/models/cart.rb":              "class Cart\n  def a\n    Category.first\n  end\nend\n",
			"app/views/orders/show.html.erb":  "<%= render \"line\", a: 1 %>\n<%= render partial: \"shared/menu\" %>\n",
			"app/views/orders/_line.html.erb": "a\n",
			"app/views/carts/_line.html.erb":  "a\n",
			"app/views/shared/_menu.html.erb": "a\n",
			"docs/_layouts/page.html":         "{%- include nav/top.html a=1 %}\n",
			"docs/_includes/nav/top.html":     "a\n",
		}, "app/models/cart.rb -> app/models/category.rb, app/models/category.rb -> app/models/order_line.rb, app/models/order_line.rb -> app/models/category.rb, app/views/orders/show.html.erb -> app/views/orders/_line.html.erb, app/views/orders/show.html.erb -> app/views/shared/_menu.html.erb, docs/_layouts/page.html -> docs/_includes/nav/top.html"},
		{"go, names of the library, systems and routes of tests", map[string]string{
			"go.mod":             "module example.com/shop\n",
			"cart/cart.go":       "package cart\n\ntype Cart struct{ ID int }\n\nfunc (c *Cart) Header() {}\n\nfunc (c *Cart) Status() {}\n\nfunc (c *Cart) Checkout() {}\n",
			"cart/path.go":       "package cart\n\nfunc Path() {}\n",
			"cart/path_linux.go": "package cart\n\nfunc Path() {}\n",
			"web.go":             "package main\n\nimport (\n\t\"net/http\"\n\n\t\"example.com/shop/cart\"\n)\n\nfunc show(w http.ResponseWriter, r *http.Response) {\n\tcart.Path()\n\tw.Header()\n\tr.Status = \"\"\n}\n",
			"pay.go":             "package main\n\nimport _ \"example.com/shop/cart\"\n\nfunc pay(c interface{ Checkout() }) { c.Checkout() }\n",
			"a_test.go":          "package main\n\nfunc TestA() { mux.Get(\"/orders\", h) }\n",
			"b_test.go":          "package main\n\nfunc TestB() { mux.Get(\"/orders\", h) }\n",
		}, "pay.go -> cart/cart.go, web.go -> cart/path.go"},
		{"rust, names of a module and crates of tests", map[string]string{
			"Cargo.toml":          "[package]\nname = \"shop\"\n",
			"src/lib.rs":          "mod filter;\npub use filter::SizeFilter;\n",
			"src/filter/mod.rs":   "mod size;\npub use self::size::SizeFilter;\n\npub struct Plain;\n",
			"src/filter/size.rs":  "pub struct SizeFilter;\n",
			"src/walk.rs":         "use crate::filter::{Plain, SizeFilter};\n",
			"tests/all.rs":        "mod helper;\nmod orders;\n",
			"tests/helper.rs":     "pub struct Dir;\n",
			"tests/orders.rs":     "use crate::helper::Dir;\nuse shop::SizeFilter;\n",
			"examples/measure.rs": "use shop::SizeFilter;\n",
		}, "examples/measure.rs -> src/filter/size.rs, src/filter/mod.rs -> src/filter/size.rs, src/lib.rs -> src/filter/mod.rs, src/lib.rs -> src/filter/size.rs, src/walk.rs -> src/filter/mod.rs, src/walk.rs -> src/filter/size.rs, tests/all.rs -> tests/helper.rs, tests/all.rs -> tests/orders.rs, tests/orders.rs -> src/filter/size.rs, tests/orders.rs -> tests/helper.rs"},
		{"java, annotations", map[string]string{
			"src/shop/Retry.java": "package shop;\n\npublic @interface Retry {\n}\n",
			"src/web/Cart.java":   "package web;\n\nimport shop.Retry;\n\n@Retry\nclass Cart {\n}\n",
			"src/web/Entry.java":  "package web;\n\nclass Entry {\n}\n",
			"src/web/Table.java":  "package web;\n\nclass Table {\n  Map.Entry first;\n}\n",
		}, "src/web/Cart.java -> src/shop/Retry.java"},
		{"kotlin, several platforms", map[string]string{
			"src/appleMain/kotlin/Text.kt":   "package shop\n\nactual class Text\n",
			"src/commonMain/kotlin/Text.kt":  "package shop\n\nexpect class Text\n\nexpect class Failure\n",
			"src/commonMain/kotlin/Order.kt": "package shop\n\nclass Order\n\nval Text.size: Int get() = 1\n",
			"src/jvmMain/kotlin/Place.kt":    "package shop\n\nfun order() {}\n",
			"src/jvmMain/kotlin/Cart.kt":     "package web\n\nimport shop.Order\nimport shop.Text\n\nval text = Text(Order())\n",
			"src/jvmMain/kotlin/Read.kt":     "package shop\n\nimport java.io.Failure\n\nfun read() { throw Failure() }\n",
		}, "src/appleMain/kotlin/Text.kt -> src/commonMain/kotlin/Text.kt, src/commonMain/kotlin/Order.kt -> src/commonMain/kotlin/Text.kt, src/jvmMain/kotlin/Cart.kt -> src/commonMain/kotlin/Order.kt, src/jvmMain/kotlin/Cart.kt -> src/commonMain/kotlin/Text.kt"},
		{"csharp, programs, attributes, partial classes and properties", map[string]string{
			"Shop/Basket.Total.cs":   "namespace Shop;\n\npublic partial class Basket\n{\n    Line first;\n}\n",
			"Shop/Basket.cs":         "namespace Shop;\n\npublic partial class Basket\n{\n    class Line\n    {\n    }\n}\n",
			"Shop/RetryAttribute.cs": "namespace Shop;\n\npublic class RetryAttribute\n{\n}\n",
			"Shop/Address.cs":        "namespace Shop;\n\npublic class Address\n{\n}\n",
			"Shop/Order.cs":          "namespace Shop;\n\npublic class Order\n{\n    [Retry]\n    void Send()\n    {\n        mail.Address = 1;\n    }\n}\n",
			"Program.cs":             "using Shop;\n\nvar basket = new Basket();\n",
		}, "Program.cs -> Shop/Basket.cs, Shop/Basket.Total.cs -> Shop/Basket.cs, Shop/Order.cs -> Shop/RetryAttribute.cs"},
		{"swift, inner types", map[string]string{
			"Sources/Order.swift":      "struct Order {\n}\n",
			"Sources/Order+Kind.swift": "extension Order {\n  enum Kind {\n  }\n  enum Result {\n  }\n}\n",
			"Sources/Cart.swift":       "struct Cart {\n  let kind: Order.Kind\n}\n",
			"Sources/Load.swift":       "func load() -> Result<Int, Error> {\n}\n",
		}, "Sources/Cart.swift -> Sources/Order+Kind.swift, Sources/Cart.swift -> Sources/Order.swift, Sources/Order+Kind.swift -> Sources/Order.swift"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ix := project(t, c.files)
			got := map[string]bool{}
			for i, f := range ix.G.Files {
				for _, l := range ix.G.Links[i] {
					if l.Out && l.Rel != graph.Twin {
						got[f.Path+" -> "+ix.G.Files[l.To].Path] = true
					}
				}
			}
			all := make([]string, 0, len(got))
			for s := range got {
				all = append(all, s)
			}
			sort.Strings(all)
			if s := strings.Join(all, ", "); s != c.links {
				t.Errorf("links\n%s\nwant\n%s", s, c.links)
			}
			if len(ix.G.Missing) > 0 {
				t.Errorf("not found %v", ix.G.Missing)
			}
		})
	}
}

// A dotted name can be asked for as the outline shows it, or by its last part.
func TestUsageOfUnusualNames(t *testing.T) {
	ix := project(t, map[string]string{
		"lib/user.ex": "defmodule Shop.User do\n  def a, do: 1\nend\n",
		"lib/web.ex":  "defmodule Shop.Web do\n  alias Shop.User\n  def b, do: User.a()\nend\n",
		"src/t.ts":    "export const t = init()\nexport type $Root = 1\nexport const a = t.b\n",
		"src/long.ts": "export const " + strings.Repeat("a", 60) + " = 1\n",
		"src/dom.js":  "export const $ = (q) => document.querySelector(q)\n$('a')\n",
		"lib/list.rb": "class List\n  def [](i)\n    @items[i] || []\n  end\nend\n",
	})
	for _, c := range [][3]string{
		{"lib/user.ex", "Shop.User", "2 lines in 2 code files"}, {"lib/user.ex", "User", "3 lines in 2 code files"},
		{"src/t.ts", "t", "2 lines in 1 code files"}, {"src/t.ts", "$Root", "1 lines in 1 code files"}, {"src/long.ts", strings.Repeat("a", 60), "1 lines in 1 code files"},
		{"src/dom.js", "$", "2 lines in 1 code files"}, {"lib/list.rb", "[]", "2-4\nan operator"},
	} {
		s, err := ix.Related(c[0], c[1], 0)
		if err != nil || !strings.Contains(s, c[2]) {
			t.Errorf("%v: %v\n%s", c, err, s)
		}
	}
}

func TestLanguages(t *testing.T) {
	for _, c := range projects {
		t.Run(c.name, func(t *testing.T) {
			ix := project(t, c.files)
			got := map[string]bool{}
			var all []string
			for i, f := range ix.G.Files {
				for _, l := range ix.G.Links[i] {
					if l.Out && l.Rel != graph.Twin {
						s := f.Path + " -> " + ix.G.Files[l.To].Path
						got[s] = true
						all = append(all, s)
					}
				}
				for _, y := range f.Syms {
					s := f.Path + " " + y.Name + " " + span(y.Start, y.End)
					if y.Start == y.End {
						s = f.Path + " " + y.Name + " " + span(y.Start, y.Start) + "-" + span(y.Start, y.Start)
					}
					got[s] = true
					all = append(all, s)
				}
			}
			for _, w := range append(c.links, c.syms...) {
				if !got[w] {
					t.Errorf("missing %q in\n%s", w, strings.Join(all, "\n"))
				}
			}
			if c.name == "go" && got["order/order.go -> order/other.go"] {
				t.Error("files of one package are linked although they do not use each other")
			}
		})
	}
}

// The name that is used most decides about the weight of a link, in whatever
// order the names are imported.
func TestWeightOfSeveralNames(t *testing.T) {
	weight := func(names string) (float64, float64) {
		ix := project(t, map[string]string{
			"shop/__init__.py": "", "shop/models.py": "class Config:\n    pass\n\n\nclass Order:\n    pass\n", "shop/printing.py": "class Printer:\n    pass\n",
			"shop/main.py": "from .models import " + names + "\nfrom .printing import Printer\n\nConfig()\nPrinter()\nPrinter()\n" + strings.Repeat("Order()\n", 30),
		})
		w := ix.G.W[ix.G.ByPath["shop/main.py"]]
		return w[ix.G.ByPath["shop/models.py"]], w[ix.G.ByPath["shop/printing.py"]]
	}
	a, printer := weight("Config, Order")
	b, _ := weight("Order, Config")
	if a != b || a <= printer {
		t.Errorf("%v and %v, printing %v", a, b, printer)
	}
}
