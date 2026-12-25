from datetime import datetime
s= [i for i in range(1, 93)]
x=s.index(datetime.now().day)
y=12-datetime.now().month+1
print(x*y)
print(f'c {datetime.now().day*(12-datetime.now().month+1)} днём зимы')



