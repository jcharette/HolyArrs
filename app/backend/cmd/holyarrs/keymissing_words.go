package main

import "strings"

// keyNotInConfig is the line the missing master key page adds, in each app
// language: where HolyArrs looked and what to check. Only fixed text, so
// the open page shows no file names or paths.
var keyNotInConfig = map[string]string{
	"ar":     "بحث HolyArrs في /config ولم يجد فيه أي مفتاح رئيسي. تحقّق من أن المجلد المربوط بـ /config ما زال يحتوي ملفات HolyArrs وأنه لم يُنقل.",
	"bg":     "HolyArrs потърси в /config и не намери главен ключ там. Проверете дали папката, свързана с /config, все още съдържа файловете на HolyArrs и не е преместена.",
	"bn":     "HolyArrs /config-এ খুঁজেছে, কিন্তু সেখানে কোনো মাস্টার কী পায়নি। দেখে নিন /config-এর সঙ্গে যুক্ত ফোল্ডারে এখনও HolyArrs-এর ফাইলগুলো আছে এবং সেটি সরানো হয়নি।",
	"ca":     "HolyArrs ha buscat a /config i no hi ha trobat cap clau mestra. Comprova que la carpeta assignada a /config encara conté els fitxers d'HolyArrs i que no s'ha mogut.",
	"cs":     "HolyArrs hledal v /config a nenašel tam hlavní klíč. Zkontrolujte, že složka připojená na /config stále obsahuje soubory HolyArrs a nebyla přesunuta.",
	"da":     "HolyArrs kiggede i /config og fandt ingen hovednøgle der. Tjek, at mappen, der er koblet til /config, stadig indeholder HolyArrs' filer og ikke er blevet flyttet.",
	"de":     "HolyArrs hat in /config nachgesehen und dort keinen Hauptschlüssel gefunden. Prüfe, ob der als /config eingebundene Ordner noch die Dateien von HolyArrs enthält und nicht verschoben wurde.",
	"el":     "Το HolyArrs έψαξε στο /config και δεν βρήκε εκεί κύριο κλειδί. Ελέγξτε ότι ο φάκελος που αντιστοιχεί στο /config περιέχει ακόμα τα αρχεία του HolyArrs και δεν έχει μετακινηθεί.",
	"en":     "HolyArrs looked in /config and found no master key there. Check that the folder mapped to /config still holds HolyArrs's files and was not moved.",
	"es-419": "HolyArrs buscó en /config y no encontró ninguna clave maestra. Verifica que la carpeta asignada a /config todavía tenga los archivos de HolyArrs y que no se haya movido.",
	"eu":     "HolyArrs-ek /config karpetan begiratu du eta ez du gako nagusirik aurkitu. Egiaztatu /config-era lotutako karpetak oraindik HolyArrs-en fitxategiak dituela eta ez dela lekuz aldatu.",
	"es":     "HolyArrs buscó en /config y no encontró ninguna clave maestra. Comprueba que la carpeta asignada a /config todavía tiene los archivos de HolyArrs y que no se movió.",
	"et":     "HolyArrs otsis kaustast /config ega leidnud sealt peavõtit. Kontrolli, et /config'iga seotud kaust sisaldab endiselt HolyArrsi faile ja seda pole teisaldatud.",
	"fa":     "HolyArrs در /config جستجو کرد و هیچ کلید اصلی‌ای آنجا پیدا نکرد. بررسی کنید که پوشه‌ای که به /config وصل است هنوز فایل‌های HolyArrs را دارد و جابه‌جا نشده است.",
	"fi":     "HolyArrs etsi kansiosta /config eikä löytänyt sieltä pääavainta. Tarkista, että /config-polkuun liitetty kansio sisältää yhä HolyArrsin tiedostot eikä sitä ole siirretty.",
	"fil":    "Tumingin ang HolyArrs sa /config at walang nakitang master key doon. Tiyaking nasa folder na naka-map sa /config pa rin ang mga file ng HolyArrs at hindi ito nailipat.",
	"fr":     "HolyArrs a cherché dans /config et n'y a trouvé aucune clé maîtresse. Vérifiez que le dossier associé à /config contient toujours les fichiers de HolyArrs et qu'il n'a pas été déplacé.",
	"he":     "HolyArrs חיפש ב־/config ולא מצא שם מפתח אב. בדוק שהתיקייה שממופה ל־/config עדיין מכילה את הקבצים של HolyArrs ושהיא לא הועברה.",
	"hi":     "HolyArrs ने /config में देखा, पर वहाँ कोई मास्टर कुंजी नहीं मिली। जांचें कि /config से जुड़े फ़ोल्डर में अब भी HolyArrs की फ़ाइलें हैं और उसे कहीं और नहीं ले जाया गया है।",
	"hr":     "HolyArrs je tražio u /config i ondje nije pronašao glavni ključ. Provjeri sadrži li mapa povezana s /config još uvijek datoteke HolyArrsa i da nije premještena.",
	"hu":     "A HolyArrs a /config mappában keresett, de nem talált ott főkulcsot. Ellenőrizze, hogy a /config-hoz csatolt mappa még tartalmazza-e a HolyArrs fájljait, és nincs-e áthelyezve.",
	"id":     "HolyArrs mencari di /config dan tidak menemukan kunci utama di sana. Pastikan folder yang dipetakan ke /config masih berisi file HolyArrs dan tidak dipindahkan.",
	"is":     "HolyArrs leitaði í /config og fann engan aðallykil þar. Athugaðu að mappan sem er tengd við /config innihaldi enn skrár HolyArrs og hafi ekki verið færð.",
	"it":     "HolyArrs ha cercato in /config e non ha trovato nessuna chiave principale. Controlla che la cartella collegata a /config contenga ancora i file di HolyArrs e che non sia stata spostata.",
	"ja":     "HolyArrs は /config を確認しましたが、マスターキーが見つかりませんでした。/config に割り当てたフォルダーに HolyArrs のファイルが残っていて、移動されていないか確認してください。",
	"ko":     "HolyArrs가 /config에서 찾아봤지만 마스터 키가 없었습니다. /config에 연결된 폴더에 HolyArrs 파일이 아직 있는지, 폴더가 옮겨지지 않았는지 확인하세요.",
	"lt":     "HolyArrs ieškojo /config ir ten nerado pagrindinio rakto. Patikrinkite, ar su /config susietame aplanke vis dar yra HolyArrs failai ir ar jis nebuvo perkeltas.",
	"lv":     "HolyArrs meklēja mapē /config un tur neatrada galveno atslēgu. Pārbaudi, vai mapē, kas piesaistīta /config, joprojām ir HolyArrs faili un vai tā nav pārvietota.",
	"ms":     "HolyArrs mencari dalam /config dan tidak menemui kunci induk di situ. Semak bahawa folder yang dipetakan ke /config masih menyimpan fail HolyArrs dan tidak dialihkan.",
	"nb":     "HolyArrs så i /config og fant ingen hovednøkkel der. Sjekk at mappen som er koblet til /config, fortsatt har filene til HolyArrs og ikke er flyttet.",
	"nl":     "HolyArrs heeft in /config gezocht en daar geen hoofdsleutel gevonden. Controleer of de map die aan /config is gekoppeld nog de bestanden van HolyArrs bevat en niet is verplaatst.",
	"pl":     "HolyArrs szukał w /config i nie znalazł tam klucza głównego. Sprawdź, czy folder podpięty pod /config nadal zawiera pliki HolyArrs i nie został przeniesiony.",
	"pt-br":  "O HolyArrs procurou em /config e não encontrou nenhuma chave mestra. Confira se a pasta mapeada para /config ainda tem os arquivos do HolyArrs e não foi movida.",
	"pt-pt":  "O HolyArrs procurou em /config e não encontrou nenhuma chave mestra. Verifique se a pasta mapeada para /config ainda tem os ficheiros do HolyArrs e não foi movida.",
	"ro":     "HolyArrs a căutat în /config și nu a găsit acolo nicio cheie principală. Verifică dacă folderul asociat cu /config conține încă fișierele HolyArrs și nu a fost mutat.",
	"ru":     "HolyArrs искал в /config и не нашёл там главный ключ. Проверьте, что папка, подключённая к /config, всё ещё содержит файлы HolyArrs и не была перемещена.",
	"sk":     "HolyArrs hľadal v /config a nenašiel tam hlavný kľúč. Skontrolujte, či priečinok pripojený k /config stále obsahuje súbory HolyArrs a nebol presunutý.",
	"sr":     "HolyArrs је тражио у /config и тамо није нашао главни кључ. Провери да ли фасцикла повезана са /config и даље садржи датотеке HolyArrs-а и да није премештена.",
	"sv":     "HolyArrs letade i /config och hittade ingen huvudnyckel där. Kontrollera att mappen som är kopplad till /config fortfarande innehåller HolyArrs filer och inte har flyttats.",
	"ta":     "HolyArrs /config-இல் தேடியது, ஆனால் அங்கு முதன்மை விசை இல்லை. /config-உடன் இணைக்கப்பட்ட கோப்புறையில் HolyArrs கோப்புகள் இன்னும் உள்ளனவா, அது நகர்த்தப்படவில்லையா என்று சரிபார்க்கவும்.",
	"th":     "HolyArrs ค้นหาใน /config แล้วแต่ไม่พบคีย์หลักที่นั่น ตรวจสอบว่าโฟลเดอร์ที่แมปกับ /config ยังมีไฟล์ของ HolyArrs อยู่และไม่ได้ถูกย้ายไปที่อื่น",
	"tr":     "HolyArrs /config içinde aradı ama orada ana anahtar bulamadı. /config'e bağlı klasörün hâlâ HolyArrs dosyalarını içerdiğini ve taşınmadığını kontrol edin.",
	"uk":     "HolyArrs шукав у /config і не знайшов там головного ключа. Перевірте, що папка, підключена до /config, досі містить файли HolyArrs і не була переміщена.",
	"vi":     "HolyArrs đã tìm trong /config nhưng không thấy khóa chính nào. Hãy kiểm tra thư mục được gắn vào /config vẫn còn các tệp của HolyArrs và chưa bị di chuyển.",
	"zh-cn":  "HolyArrs 在 /config 中查找过，但没有找到主密钥。请检查映射到 /config 的文件夹是否仍保存着 HolyArrs 的文件，且没有被移走。",
	"zh-tw":  "HolyArrs 在 /config 中找過，但沒有找到主金鑰。請檢查對應到 /config 的資料夾是否仍保存著 HolyArrs 的檔案，且沒有被移走。",
	"bs":     "HolyArrs je tražio u /config i tamo nije pronašao glavni ključ. Provjeri da folder povezan na /config i dalje sadrži datoteke HolyArrsa i da nije premješten.",
	"sl":     "HolyArrs je iskal v /config in tam ni našel glavnega ključa. Preveri, ali mapa, povezana na /config, še vedno vsebuje datoteke HolyArrs in ni bila premaknjena.",
	"ml":     "HolyArrs /config-ൽ നോക്കിയെങ്കിലും അവിടെ മാസ്റ്റർ കീ കണ്ടെത്തിയില്ല. /config-ലേക്ക് മാപ്പ് ചെയ്ത ഫോൾഡറിൽ HolyArrs-ന്റെ ഫയലുകൾ ഇപ്പോഴും ഉണ്ടെന്നും അത് നീക്കിയിട്ടില്ലെന്നും പരിശോധിക്കുക.",
	"te":     "HolyArrs /config‌లో వెతికింది, కానీ అక్కడ మాస్టర్ కీ కనబడలేదు. /config‌కు మ్యాప్ చేసిన ఫోల్డర్‌లో HolyArrs ఫైళ్లు ఇంకా ఉన్నాయని, దాన్ని వేరే చోటికి తరలించలేదని సరిచూడండి.",
	"ur":     "HolyArrs نے /config میں دیکھا لیکن وہاں کوئی ماسٹر کی نہیں ملی۔ چیک کریں کہ /config سے جڑے فولڈر میں ابھی بھی HolyArrs کی فائلیں موجود ہیں اور اسے منتقل نہیں کیا گیا۔",
	"ps":     "HolyArrs په /config کې وکتل خو هلته یې اصلي کیلي ونه موندله. وګورئ چې هغه فولډر چې له /config سره تړل شوی لا هم د HolyArrs فایلونه لري او نه دی لېږدول شوی.",
	"mr":     "HolyArrs ने /config मध्ये पाहिले पण तिथे मास्टर की सापडली नाही. /config शी जोडलेल्या फोल्डरमध्ये अजूनही HolyArrs च्या फाइल्स आहेत आणि तो हलवलेला नाही हे तपासा.",
	"gu":     "HolyArrs એ /config માં જોયું પણ ત્યાં માસ્ટર કી મળી નહીં. /config સાથે જોડાયેલા ફોલ્ડરમાં હજી પણ HolyArrs ની ફાઇલો છે અને તે ખસેડાયું નથી તે તપાસો.",
	"kn":     "HolyArrs /config ನಲ್ಲಿ ಹುಡುಕಿತು ಆದರೆ ಅಲ್ಲಿ ಮಾಸ್ಟರ್ ಕೀ ಸಿಗಲಿಲ್ಲ. /config ಗೆ ಜೋಡಿಸಿದ ಫೋಲ್ಡರ್‌ನಲ್ಲಿ ಇನ್ನೂ HolyArrs ಫೈಲ್‌ಗಳಿವೆ ಮತ್ತು ಅದನ್ನು ಸರಿಸಲಾಗಿಲ್ಲ ಎಂದು ಪರಿಶೀಲಿಸಿ.",
	"pa":     "HolyArrs ਨੇ /config ਵਿੱਚ ਦੇਖਿਆ ਪਰ ਉੱਥੇ ਕੋਈ ਮਾਸਟਰ ਕੁੰਜੀ ਨਹੀਂ ਮਿਲੀ। ਜਾਂਚ ਕਰੋ ਕਿ /config ਨਾਲ ਜੋੜਿਆ ਫੋਲਡਰ ਅਜੇ ਵੀ HolyArrs ਦੀਆਂ ਫਾਈਲਾਂ ਰੱਖਦਾ ਹੈ ਅਤੇ ਹਿਲਾਇਆ ਨਹੀਂ ਗਿਆ।",
	"ne":     "HolyArrs ले /config मा हेर्‍यो तर त्यहाँ कुनै मास्टर कुञ्जी भेटिएन। /config सँग जोडिएको फोल्डरमा अझै HolyArrs का फाइलहरू छन् र त्यो सारिएको छैन भनी जाँच गर्नुहोस्।",
	"si":     "HolyArrs /config තුළ සෙව්වා, නමුත් එහි ප්‍රධාන යතුරක් හමු නොවීය. /config වෙත සම්බන්ධ කළ ෆෝල්ඩරයේ තවමත් HolyArrs ගොනු ඇති බවත් එය ගෙන නොගිය බවත් පරීක්ෂා කරන්න.",
	"my":     "HolyArrs သည် /config ထဲတွင် ရှာဖွေခဲ့သော်လည်း master key မတွေ့ပါ။ /config နှင့် ချိတ်ထားသော ဖိုင်တွဲတွင် HolyArrs ၏ ဖိုင်များ ရှိနေဆဲဖြစ်ပြီး ရွှေ့မထားကြောင်း စစ်ဆေးပါ။",
	"km":     "HolyArrs បានរកមើលក្នុង /config ប៉ុន្តែមិនឃើញសោមេនៅទីនោះទេ។ សូមពិនិត្យថាថតដែលភ្ជាប់ទៅ /config នៅតែមានឯកសាររបស់ HolyArrs ហើយមិនត្រូវបានផ្លាស់ទីទេ។",
	"am":     "HolyArrs በ /config ውስጥ ፈልጎ ዋና ቁልፍ አላገኘም። ከ /config ጋር የተገናኘው አቃፊ አሁንም የ HolyArrs ፋይሎችን እንደያዘ እና እንዳልተዛወረ ያረጋግጡ።",
	"sw":     "HolyArrs ilitafuta katika /config na haikupata ufunguo mkuu hapo. Hakikisha kwamba folda iliyounganishwa na /config bado ina faili za HolyArrs na haijahamishwa.",
	"zu":     "I-HolyArrs ibheke ku-/config kodwa ayitholanga ukhiye omkhulu lapho. Hlola ukuthi ifolda exhunywe ku-/config isenawo amafayela e-HolyArrs futhi ayisuswanga.",
	"af":     "HolyArrs het in /config gekyk en geen hoofsleutel daar gevind nie. Maak seker dat die vouer wat aan /config gekoppel is steeds HolyArrs se lêers bevat en nie geskuif is nie.",
	"uz":     "HolyArrs /config ichidan qidirdi, lekin u yerda asosiy kalit topilmadi. /config ga ulangan jildda HolyArrs fayllari hali ham borligini va u koʻchirilmaganini tekshiring.",
	"kk":     "HolyArrs /config қалтасынан басты кілтті таппады. /config-қа қосылған қалта әлі де HolyArrs файлдарын сақтайтынын және жылжытылмағанын тексеріңіз.",
	"az":     "HolyArrs /config qovluğunda baxdı və orada əsas açar tapmadı. /config ilə bağlanan qovluğun hələ də HolyArrs fayllarını saxladığını və köçürülmədiyini yoxlayın.",
	"ka":     "HolyArrs-მა /config-ში მთავარი გასაღები ვერ იპოვა. შეამოწმეთ, რომ /config-ზე მიბმული საქაღალდე ისევ ინახავს HolyArrs-ის ფაილებს და არ არის გადატანილი.",
	"hy":     "HolyArrs-ը /config-ում գլխավոր բանալի չգտավ։ Ստուգեք, որ /config-ին կապված թղթապանակը դեռ պահում է HolyArrs-ի ֆայլերը և տեղափոխված չէ։",
	"mn":     "HolyArrs /config дотроос үндсэн түлхүүр олсонгүй. /config-д холбосон хавтас HolyArrs-ийн файлуудыг хадгалсаар байгаа бөгөөд зөөгдөөгүй эсэхийг шалгана уу.",
	"sq":     "HolyArrs kërkoi në /config dhe nuk gjeti asnjë çelës kryesor atje. Kontrolloni që dosja e lidhur me /config ende mban skedarët e HolyArrs dhe nuk është zhvendosur.",
	"mk":     "HolyArrs провери во /config и таму не најде главен клуч. Проверете дали папката поврзана со /config сè уште ги содржи датотеките на HolyArrs и дали не е преместена.",
	"gl":     "HolyArrs mirou en /config e non atopou ningunha chave mestra alí. Comproba que o cartafol asociado a /config aínda garda os ficheiros de HolyArrs e que non se moveu.",
	"cy":     "Edrychodd HolyArrs yn /config ac ni ddaeth o hyd i brif allwedd yno. Gwiriwch fod y ffolder sydd wedi'i fapio i /config yn dal i gynnwys ffeiliau HolyArrs ac nad yw wedi'i symud.",
	"fr-ca":  "HolyArrs a cherché dans /config et n’y a trouvé aucune clé principale. Vérifiez que le dossier associé à /config contient toujours les fichiers de HolyArrs et qu’il n’a pas été déplacé.",
	"nn":     "HolyArrs leita i /config og fann ingen hovudnøkkel der. Sjekk at mappa som er kopla til /config, framleis inneheld filene til HolyArrs og ikkje er flytta.",
	"lb":     "HolyArrs huet an /config nogekuckt an do keen Haaptschlëssel fonnt. Kuck, ob an deem Dossier, deen /config zougeuerdent ass, nach d'Fichiere vun HolyArrs leien an ob en net geréckelt gouf.",
	"ga":     "D'fhéach HolyArrs san fhillteán /config agus níor aimsigh sé máistireochair ann. Seiceáil go bhfuil comhaid HolyArrs fós san fhillteán atá mapáilte chuig /config agus nár bogadh an fillteán.",
	"mt":     "HolyArrs fittex f'/config u ma sab l-ebda ċavetta ewlenija hemmhekk. Iċċekkja li l-fowlder immappjat ma' /config għad fih il-fajls ta' HolyArrs u li ma tmexxiex.",
	"be":     "HolyArrs праверыў папку /config і не знайшоў там галоўнага ключа. Праверце, ці ў папцы, прывязанай да /config, па-ранейшаму ляжаць файлы HolyArrs і ці не перамясцілі іх.",
	"eo":     "HolyArrs serĉis en /config kaj ne trovis tie ĉefŝlosilon. Kontrolu, ĉu la dosierujo ligita al /config plu enhavas la dosierojn de HolyArrs kaj ne estis movita.",
	"ku":     "HolyArrs di /config de geriya, lê li wir kilîta sereke nehat dîtin. Li peldanka ku bi /config ve girêdayî ye binêre: divê dosyeyên HolyArrs hê tê de bin û ew nehatibe veguhastin.",
	"ky":     "HolyArrs /config папкасынан башкы ачкычты тапкан жок. /config жолуна туташтырылган папкада HolyArrs файлдары дагы эле бар экенин жана ал папка башка жакка жылдырылбаганын текшериңиз.",
	"lo":     "HolyArrs ຊອກຫາໃນ /config ແລ້ວ ແຕ່ບໍ່ພົບກະແຈຫຼັກຢູ່ໃນນັ້ນ. ກວດເບິ່ງວ່າໂຟນເດີທີ່ຈັບຄູ່ກັບ /config ຍັງມີໄຟລ໌ຂອງ HolyArrs ຢູ່ ແລະ ໂຟນເດີນັ້ນບໍ່ໄດ້ຖືກຍ້າຍ.",
	"tg":     "HolyArrs дар /config ҷустуҷӯ кард ва калиди асосиро наёфт. Санҷед, ки файлҳои HolyArrs ҳанӯз дар ҷузвдони ба /config пайвастшуда ҳастанд ва ин ҷузвдон ба ҷойи дигар кӯчонида нашудааст.",
	"as":     "HolyArrs এপে /config ফোল্ডাৰত চালে, কিন্তু তাত কোনো মাষ্টাৰ কী নাপালে। /config হিচাপে মেপ কৰা ফোল্ডাৰটো স্থানান্তৰ কৰা হোৱা নাই আৰু তাত HolyArrs এপৰ ফাইলবোৰ এতিয়াও আছে বুলি নিশ্চিত কৰক।",
	"ceb":    "Gisusi sa HolyArrs ang /config ug walay nakit-an nga master key didto. Susiha kon naa pa ba ang mga file sa HolyArrs sa folder nga naka-map sa /config ug kon wala ba kini mabalhin.",
	"jv":     "HolyArrs wis nggolèki ing /config nanging ora nemokaké kunci utama ing kana. Priksa apa folder sing disambungaké menyang /config isih isi file HolyArrs lan ora dipindhah.",
	"or":     "HolyArrs /config ଫୋଲ୍ଡରରେ ଖୋଜିଲା, କିନ୍ତୁ ସେଠାରେ କୌଣସି ମାଷ୍ଟର କୀ ପାଇଲା ନାହିଁ। ଯାଞ୍ଚ କରନ୍ତୁ ଯେ /config ସହ ମ୍ୟାପ ହୋଇଥିବା ଫୋଲ୍ଡରରେ ଏବେ ବି HolyArrs ଆପର ଫାଇଲ ଅଛି ଏବଂ ଫୋଲ୍ଡରଟି ଅନ୍ୟ ଜାଗାକୁ ଘୁଞ୍ଚାଯାଇନାହିଁ।",
	"su":     "HolyArrs geus néangan dina /config, tapi konci utama teu kapanggih di dinya. Pariksa naha folder nu dipetakeun ka /config eusina berkas HolyArrs kénéh jeung teu dipindahkeun ka tempat séjén.",
}

// rightToLeft are the app languages written right to left.
var rightToLeft = map[string]bool{"ar": true, "fa": true, "he": true, "ur": true, "ps": true}

// keyLine is the /config line for an app language, English when there is
// none. The page is plain text, which browsers lay out left to right, so a
// right-to-left line goes in a right-to-left isolate to keep its pieces in
// order.
func keyLine(lang string) string {
	line, ok := keyNotInConfig[lang]
	if !ok {
		return keyNotInConfig["en"]
	}
	if rightToLeft[lang] {
		// The path keeps its own left-to-right order inside the sentence.
		line = strings.ReplaceAll(line, "/config", "⁦/config⁩")
		return "⁧" + line + "⁩"
	}
	return line
}
